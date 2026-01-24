package netipc

import (
	"os"
	"path/filepath"
	"time"
)

const (
	// AppGroupID is the macOS App Group identifier shared between the Go daemon and the Network Extension.
	AppGroupID = "group.io.iraven.netmap"

	// RulesFileName is the name of the compiled rules file in the App Group container.
	RulesFileName = "rules.json"

	// GeoIPFileName is the name of the GeoIP database in the App Group container.
	GeoIPFileName = "GeoLite2-City.mmdb"

	// EventsSocketName is the Unix socket for extension event reporting.
	EventsSocketName = "events.sock"
)

// ExtensionEvent represents an event reported by the Network Extension.
type ExtensionEvent struct {
	Timestamp     time.Time `json:"timestamp"`
	FlowID        string    `json:"flow_id"`
	AppIdentifier string    `json:"app_identifier"`
	AppName       string    `json:"app_name"`
	RemoteIP      string    `json:"remote_ip"`
	RemotePort    uint16    `json:"remote_port"`
	LocalPort     uint16    `json:"local_port"`
	Protocol      string    `json:"protocol"` // TCP or UDP
	Country       string    `json:"country"`
	Action        string    `json:"action"` // ALLOW or DROP
	RuleID        string    `json:"rule_id,omitempty"`
}

// AppGroupContainerPath returns the path to the App Group shared container.
func AppGroupContainerPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Group Containers", AppGroupID)
}

// RulesFilePath returns the full path to the rules.json file.
func RulesFilePath() string {
	return filepath.Join(AppGroupContainerPath(), RulesFileName)
}

// GeoIPFilePath returns the full path to the GeoIP database in the container.
func GeoIPFilePath() string {
	return filepath.Join(AppGroupContainerPath(), GeoIPFileName)
}

// EventsSocketPath returns the full path to the events Unix socket.
func EventsSocketPath() string {
	return filepath.Join(AppGroupContainerPath(), EventsSocketName)
}
