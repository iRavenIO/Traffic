package procattr

import (
	"fmt"
	"sync"
	"time"
)

// ConfLevel represents the confidence level of process attribution.
type ConfLevel string

const (
	ConfHigh    ConfLevel = "HIGH"
	ConfMedium  ConfLevel = "MEDIUM"
	ConfLow     ConfLevel = "LOW"
	ConfUnknown ConfLevel = "UNKNOWN"
)

// Attribution holds process information for a network connection.
type Attribution struct {
	PID         int32
	ProcessName string
	BundleID    string
	ExePath     string
	Confidence  ConfLevel
}

// SocketInfo holds socket endpoint info for a process.
type SocketInfo struct {
	PID      int32
	Protocol uint8 // 6=TCP, 17=UDP
	LocalIP  string
	LocalPort uint16
	RemoteIP  string
	RemotePort uint16
}

// cacheEntry holds a cached attribution with expiry.
type cacheEntry struct {
	attr    Attribution
	expires time.Time
}

// Attributor maps network connections to processes.
type Attributor struct {
	mu         sync.RWMutex
	sockets    []SocketInfo
	cache      sync.Map // string -> cacheEntry
	cacheTTL   time.Duration
	refreshInt time.Duration
	stopCh     chan struct{}
	running    bool

	// Bundle ID cache
	bundleCache sync.Map // exePath -> bundleID
}

// NewAttributor creates a new process attributor.
func NewAttributor() *Attributor {
	return &Attributor{
		cacheTTL:   2 * time.Second,
		refreshInt: 500 * time.Millisecond,
		stopCh:     make(chan struct{}),
	}
}

// Start begins periodic socket table refresh.
func (a *Attributor) Start() {
	a.running = true
	a.refreshSockets()
	go a.refreshLoop()
}

// Stop halts the attributor.
func (a *Attributor) Stop() {
	if a.running {
		close(a.stopCh)
		a.running = false
	}
}

func (a *Attributor) refreshLoop() {
	ticker := time.NewTicker(a.refreshInt)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			a.refreshSockets()
		case <-a.stopCh:
			return
		}
	}
}

func (a *Attributor) refreshSockets() {
	sockets := listAllSockets()
	a.mu.Lock()
	a.sockets = sockets
	a.mu.Unlock()
}

// Attribute resolves a network 5-tuple to a process.
func (a *Attributor) Attribute(protocol string, localIP string, localPort uint16, remoteIP string, remotePort uint16) Attribution {
	key := fmt.Sprintf("%s:%s:%d:%s:%d", protocol, localIP, localPort, remoteIP, remotePort)

	// Check cache
	if entry, ok := a.cache.Load(key); ok {
		ce := entry.(cacheEntry)
		if time.Now().Before(ce.expires) {
			return ce.attr
		}
		a.cache.Delete(key)
	}

	attr := a.matchSocket(protocol, localIP, localPort, remoteIP, remotePort)

	// Cache result
	a.cache.Store(key, cacheEntry{
		attr:    attr,
		expires: time.Now().Add(a.cacheTTL),
	})

	return attr
}

func (a *Attributor) matchSocket(protocol string, localIP string, localPort uint16, remoteIP string, remotePort uint16) Attribution {
	a.mu.RLock()
	sockets := a.sockets
	a.mu.RUnlock()

	protoNum := uint8(6) // TCP
	if protocol == "UDP" {
		protoNum = 17
	}

	// Try exact 5-tuple match first (highest confidence)
	for _, s := range sockets {
		if s.Protocol == protoNum &&
			s.LocalPort == localPort &&
			s.RemotePort == remotePort &&
			s.LocalIP == localIP &&
			s.RemoteIP == remoteIP {
			return a.buildAttribution(s.PID, ConfHigh)
		}
	}

	// Try local port + remote IP match
	for _, s := range sockets {
		if s.Protocol == protoNum &&
			s.LocalPort == localPort &&
			s.RemoteIP == remoteIP {
			return a.buildAttribution(s.PID, ConfMedium)
		}
	}

	// Try local port only match
	for _, s := range sockets {
		if s.Protocol == protoNum && s.LocalPort == localPort {
			return a.buildAttribution(s.PID, ConfLow)
		}
	}

	return Attribution{Confidence: ConfUnknown}
}

func (a *Attributor) buildAttribution(pid int32, conf ConfLevel) Attribution {
	name := processName(pid)
	path := processPath(pid)
	bundleID := a.resolveBundleID(path)

	return Attribution{
		PID:         pid,
		ProcessName: name,
		BundleID:    bundleID,
		ExePath:     path,
		Confidence:  conf,
	}
}

func (a *Attributor) resolveBundleID(exePath string) string {
	if exePath == "" {
		return ""
	}
	if bid, ok := a.bundleCache.Load(exePath); ok {
		return bid.(string)
	}
	bid := bundleIDFromPath(exePath)
	if bid != "" {
		a.bundleCache.Store(exePath, bid)
	}
	return bid
}
