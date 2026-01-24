package capture

import (
	"fmt"
	"log"
	"net"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcap"
	"github.com/google/uuid"

	"github.com/iRavenIO/Traffic/internal/geoip"
	"github.com/iRavenIO/Traffic/internal/store"
)

// ProcessAttributor is the interface for process attribution.
type ProcessAttributor interface {
	Attribute(protocol string, localIP string, localPort uint16, remoteIP string, remotePort uint16) Attribution
}

// Attribution holds process info (matches procattr.Attribution).
type Attribution struct {
	PID         int32
	ProcessName string
	BundleID    string
	ExePath     string
	Confidence  string
}

// RuleEvaluator is the interface for rule evaluation.
type RuleEvaluator interface {
	Evaluate(appIdentifier, countryCode string) Verdict
	GetEnforcement() bool
}

// Verdict holds rule evaluation result.
type Verdict struct {
	Action string
	RuleID string
	Reason string
}

// Config holds capture configuration.
type Config struct {
	Interface    string
	SnapLen      int32
	Promiscuous  bool
	GeoIPDB      *geoip.DB
	Store        *store.Store
	Attributor   ProcessAttributor
	Rules        RuleEvaluator
	AnonymizeSrc bool
	Logger       *log.Logger
}

// Capturer handles packet capture and processing.
type Capturer struct {
	cfg      Config
	handle   *pcap.Handle
	localIPs map[string]bool
	stopCh   chan struct{}
}

// New creates a new Capturer.
func New(cfg Config) (*Capturer, error) {
	if cfg.SnapLen == 0 {
		cfg.SnapLen = 1600
	}

	localIPs, err := getLocalIPs(cfg.Interface)
	if err != nil {
		return nil, fmt.Errorf("failed to get local IPs: %w", err)
	}

	return &Capturer{
		cfg:      cfg,
		localIPs: localIPs,
		stopCh:   make(chan struct{}),
	}, nil
}

// Start begins packet capture. Blocks until Stop is called.
func (c *Capturer) Start() error {
	handle, err := pcap.OpenLive(
		c.cfg.Interface,
		c.cfg.SnapLen,
		c.cfg.Promiscuous,
		pcap.BlockForever,
	)
	if err != nil {
		return fmt.Errorf("failed to open interface %s: %w", c.cfg.Interface, err)
	}
	c.handle = handle

	// BPF filter: only IP traffic (TCP and UDP)
	filter := "(tcp or udp) and (ip or ip6)"
	if err := handle.SetBPFFilter(filter); err != nil {
		handle.Close()
		return fmt.Errorf("failed to set BPF filter: %w", err)
	}

	if c.cfg.Logger != nil {
		c.cfg.Logger.Printf("Capturing on interface %s with filter: %s", c.cfg.Interface, filter)
		c.cfg.Logger.Printf("Local IPs: %v", c.localIPsList())
	}

	packetSource := gopacket.NewPacketSource(handle, handle.LinkType())
	packets := packetSource.Packets()

	for {
		select {
		case <-c.stopCh:
			return nil
		case pkt, ok := <-packets:
			if !ok {
				return nil
			}
			c.processPacket(pkt)
		}
	}
}

// Stop halts the capture.
func (c *Capturer) Stop() {
	close(c.stopCh)
	if c.handle != nil {
		c.handle.Close()
	}
}

func (c *Capturer) processPacket(pkt gopacket.Packet) {
	var srcIP, dstIP string
	var srcPort, dstPort uint16
	var protocol string

	// Extract IP layer
	if ipv4 := pkt.Layer(layers.LayerTypeIPv4); ipv4 != nil {
		ip := ipv4.(*layers.IPv4)
		srcIP = ip.SrcIP.String()
		dstIP = ip.DstIP.String()
	} else if ipv6 := pkt.Layer(layers.LayerTypeIPv6); ipv6 != nil {
		ip := ipv6.(*layers.IPv6)
		srcIP = ip.SrcIP.String()
		dstIP = ip.DstIP.String()
	} else {
		return
	}

	// Check if outbound: source is local, destination is not local/private
	if !c.localIPs[srcIP] {
		return // not outbound
	}
	if geoip.IsPrivateIP(dstIP) {
		return // destination is local/private
	}

	// Extract transport layer
	if tcp := pkt.Layer(layers.LayerTypeTCP); tcp != nil {
		t := tcp.(*layers.TCP)
		srcPort = uint16(t.SrcPort)
		dstPort = uint16(t.DstPort)
		protocol = "TCP"

		// For TCP, only capture SYN packets (new connections) to reduce noise
		if !t.SYN || t.ACK {
			return
		}
	} else if udp := pkt.Layer(layers.LayerTypeUDP); udp != nil {
		u := udp.(*layers.UDP)
		srcPort = uint16(u.SrcPort)
		dstPort = uint16(u.DstPort)
		protocol = "UDP"
	} else {
		return
	}

	// GeoIP lookup
	geo := c.cfg.GeoIPDB.Lookup(dstIP)
	if geo.Country == "XX" || geo.Country == "LO" {
		return // unknown or local
	}

	now := time.Now().UTC()
	displaySrcIP := srcIP
	if c.cfg.AnonymizeSrc {
		displaySrcIP = "*.*.*.x"
	}

	event := &store.Event{
		ID:          uuid.New().String(),
		Timestamp:   now,
		Protocol:    protocol,
		SrcIP:       displaySrcIP,
		SrcPort:     srcPort,
		DstIP:       dstIP,
		DstPort:     dstPort,
		Country:     geo.Country,
		CountryName: geo.CountryName,
		City:        geo.City,
		Region:      geo.Region,
		Lat:         geo.Lat,
		Lon:         geo.Lon,
		ASN:         geo.ASN,
		Org:         geo.Org,
		Source:      "pcap",
		Key:         fmt.Sprintf("%s:%s:%d", protocol, dstIP, dstPort),
	}

	// Process attribution
	if c.cfg.Attributor != nil {
		attr := c.cfg.Attributor.Attribute(protocol, srcIP, srcPort, remoteIP(dstIP), dstPort)
		event.ProcessName = attr.ProcessName
		event.BundleID = attr.BundleID
		event.ExePath = attr.ExePath
		event.PID = attr.PID
		event.Confidence = attr.Confidence
	}

	// Rule evaluation
	if c.cfg.Rules != nil {
		appID := event.BundleID
		if appID == "" {
			appID = event.ProcessName
		}
		verdict := c.cfg.Rules.Evaluate(appID, geo.Country)
		event.Action = verdict.Action
		event.RuleID = verdict.RuleID
	} else {
		event.Action = "ALLOW"
	}

	if c.cfg.Store.Add(event) && c.cfg.Logger != nil {
		location := geo.CountryName
		if geo.City != "" {
			location = fmt.Sprintf("%s (%s)", geo.Country, geo.City)
		}
		appInfo := ""
		if event.ProcessName != "" {
			appInfo = fmt.Sprintf("[%s] ", event.ProcessName)
		}
		actionInfo := ""
		if event.Action == "DROP" {
			actionInfo = " (BLOCKED)"
		}
		c.cfg.Logger.Printf("%s%s %s:%d -> %s:%d %s%s",
			appInfo, protocol, displaySrcIP, srcPort, dstIP, dstPort, location, actionInfo)
	}
}

func remoteIP(ip string) string {
	return ip
}

func (c *Capturer) localIPsList() []string {
	result := make([]string, 0, len(c.localIPs))
	for ip := range c.localIPs {
		result = append(result, ip)
	}
	return result
}

// getLocalIPs returns the set of IP addresses assigned to the given interface.
func getLocalIPs(ifaceName string) (map[string]bool, error) {
	ips := make(map[string]bool)

	iface, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return nil, err
	}

	addrs, err := iface.Addrs()
	if err != nil {
		return nil, err
	}

	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip != nil {
			ips[ip.String()] = true
		}
	}

	// Also add loopback
	ips["127.0.0.1"] = true
	ips["::1"] = true

	return ips, nil
}

// ListInterfaces returns available network interfaces with their IPs.
func ListInterfaces() ([]InterfaceInfo, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	var result []InterfaceInfo
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		info := InterfaceInfo{
			Name:  iface.Name,
			Flags: iface.Flags.String(),
		}
		for _, addr := range addrs {
			info.Addrs = append(info.Addrs, addr.String())
		}
		result = append(result, info)
	}
	return result, nil
}

// InterfaceInfo holds interface details.
type InterfaceInfo struct {
	Name  string
	Flags string
	Addrs []string
}

// DefaultInterface returns the name of the default route interface.
func DefaultInterface() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "en0"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil || len(addrs) == 0 {
			continue
		}
		// Prefer interfaces starting with "en" (ethernet/wifi on macOS)
		if len(iface.Name) >= 2 && iface.Name[:2] == "en" {
			return iface.Name
		}
	}
	return "en0"
}
