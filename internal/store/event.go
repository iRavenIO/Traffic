package store

import "time"

// Event represents a captured network connection event.
type Event struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Protocol  string    `json:"protocol"` // "TCP" or "UDP"
	SrcIP     string    `json:"src_ip"`
	SrcPort   uint16    `json:"src_port"`
	DstIP     string    `json:"dst_ip"`
	DstPort   uint16    `json:"dst_port"`

	// GeoIP info
	Country     string  `json:"country"`      // ISO code
	CountryName string  `json:"country_name"` // Full name
	City        string  `json:"city,omitempty"`
	Region      string  `json:"region,omitempty"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	ASN         string  `json:"asn,omitempty"`
	Org         string  `json:"org,omitempty"`

	// Process attribution
	ProcessName string `json:"process_name,omitempty"`
	BundleID    string `json:"bundle_id,omitempty"`
	ExePath     string `json:"exe_path,omitempty"`
	PID         int32  `json:"pid,omitempty"`
	Confidence  string `json:"confidence,omitempty"` // HIGH, MEDIUM, LOW, UNKNOWN

	// Enforcement
	Action string `json:"action,omitempty"` // ALLOW, DROP
	RuleID string `json:"rule_id,omitempty"`
	Source string `json:"source,omitempty"` // pcap, extension

	// TTL
	ExpiresAt time.Time `json:"expires_at"`

	// Aggregation key: protocol:dstIP:dstPort
	Key string `json:"-"`
}

// Stats holds aggregate statistics for the current window.
type Stats struct {
	TotalEvents   int           `json:"total_events"`
	TCPCount      int           `json:"tcp_count"`
	UDPCount      int           `json:"udp_count"`
	BlockedCount  int           `json:"blocked_count"`
	TopCountries  []CountryStat `json:"top_countries"`
	TopApps       []AppStat     `json:"top_apps,omitempty"`
	EventsPerMin  float64       `json:"events_per_min"`
	EnforcementOn bool          `json:"enforcement_on"`
}

// AppStat holds per-application statistics.
type AppStat struct {
	AppName      string   `json:"app_name"`
	BundleID     string   `json:"bundle_id"`
	Count        int      `json:"count"`
	Blocked      int      `json:"blocked"`
	TopCountries []string `json:"top_countries,omitempty"`
}

// CountryStat holds per-country event count.
type CountryStat struct {
	Country     string `json:"country"`
	CountryName string `json:"country_name"`
	Count       int    `json:"count"`
}

// AggregatedMarker represents a location with multiple events.
type AggregatedMarker struct {
	Lat          float64   `json:"lat"`
	Lon          float64   `json:"lon"`
	Country      string    `json:"country"`
	CountryName  string    `json:"country_name"`
	City         string    `json:"city,omitempty"`
	Count        int       `json:"count"`
	TCPCount     int       `json:"tcp_count"`
	UDPCount     int       `json:"udp_count"`
	BlockedCount int       `json:"blocked_count"`
	LastSeen     time.Time `json:"last_seen"`
	ExpiresAt    time.Time `json:"expires_at"`
	Ports        []uint16  `json:"ports,omitempty"`
	AppName      string    `json:"app_name,omitempty"`
	AppNames     []string  `json:"app_names,omitempty"`
	Action       string    `json:"action,omitempty"`
}
