package procattr

import (
	"testing"
	"time"
)

func TestAttributorCacheTTL(t *testing.T) {
	a := NewAttributor()
	a.cacheTTL = 50 * time.Millisecond
	a.Start()
	defer a.Stop()

	// First call should return UNKNOWN (no sockets)
	attr := a.Attribute("TCP", "192.168.1.100", 12345, "8.8.8.8", 443)
	if attr.Confidence != ConfUnknown {
		t.Errorf("expected UNKNOWN confidence, got %s", attr.Confidence)
	}

	// Second call should hit cache
	attr2 := a.Attribute("TCP", "192.168.1.100", 12345, "8.8.8.8", 443)
	if attr2.Confidence != ConfUnknown {
		t.Errorf("expected cached UNKNOWN, got %s", attr2.Confidence)
	}

	// After TTL expires, should re-lookup
	time.Sleep(60 * time.Millisecond)
	attr3 := a.Attribute("TCP", "192.168.1.100", 12345, "8.8.8.8", 443)
	if attr3.Confidence != ConfUnknown {
		t.Errorf("expected UNKNOWN after cache expiry, got %s", attr3.Confidence)
	}
}

func TestMatchSocketExact(t *testing.T) {
	a := NewAttributor()

	// Inject mock sockets
	a.mu.Lock()
	a.sockets = []SocketInfo{
		{PID: 1234, Protocol: 6, LocalIP: "192.168.1.100", LocalPort: 54321, RemoteIP: "8.8.8.8", RemotePort: 443},
	}
	a.mu.Unlock()

	attr := a.matchSocket("TCP", "192.168.1.100", 54321, "8.8.8.8", 443)
	if attr.Confidence != ConfHigh {
		t.Errorf("expected HIGH confidence for exact match, got %s", attr.Confidence)
	}
	if attr.PID != 1234 {
		t.Errorf("expected PID 1234, got %d", attr.PID)
	}
}

func TestMatchSocketLocalPortOnly(t *testing.T) {
	a := NewAttributor()

	a.mu.Lock()
	a.sockets = []SocketInfo{
		{PID: 5678, Protocol: 6, LocalIP: "10.0.0.1", LocalPort: 54321, RemoteIP: "1.1.1.1", RemotePort: 80},
	}
	a.mu.Unlock()

	// Different remote IP/port, same local port
	attr := a.matchSocket("TCP", "192.168.1.100", 54321, "8.8.8.8", 443)
	if attr.Confidence != ConfLow {
		t.Errorf("expected LOW confidence for local port only, got %s", attr.Confidence)
	}
}

func TestMatchSocketNoMatch(t *testing.T) {
	a := NewAttributor()

	a.mu.Lock()
	a.sockets = []SocketInfo{
		{PID: 999, Protocol: 6, LocalIP: "10.0.0.1", LocalPort: 80, RemoteIP: "1.1.1.1", RemotePort: 80},
	}
	a.mu.Unlock()

	attr := a.matchSocket("TCP", "192.168.1.100", 54321, "8.8.8.8", 443)
	if attr.Confidence != ConfUnknown {
		t.Errorf("expected UNKNOWN for no match, got %s", attr.Confidence)
	}
}

func TestMatchSocketUDP(t *testing.T) {
	a := NewAttributor()

	a.mu.Lock()
	a.sockets = []SocketInfo{
		{PID: 1111, Protocol: 17, LocalIP: "192.168.1.100", LocalPort: 55555, RemoteIP: "8.8.4.4", RemotePort: 53},
	}
	a.mu.Unlock()

	attr := a.matchSocket("UDP", "192.168.1.100", 55555, "8.8.4.4", 53)
	if attr.Confidence != ConfHigh {
		t.Errorf("expected HIGH confidence for UDP exact match, got %s", attr.Confidence)
	}
}

func TestMatchSocketProtocolMismatch(t *testing.T) {
	a := NewAttributor()

	a.mu.Lock()
	a.sockets = []SocketInfo{
		{PID: 1111, Protocol: 6, LocalIP: "192.168.1.100", LocalPort: 55555, RemoteIP: "8.8.4.4", RemotePort: 53},
	}
	a.mu.Unlock()

	// Socket is TCP but we query UDP
	attr := a.matchSocket("UDP", "192.168.1.100", 55555, "8.8.4.4", 53)
	if attr.Confidence != ConfUnknown {
		t.Errorf("expected UNKNOWN for protocol mismatch, got %s", attr.Confidence)
	}
}

func TestBundleIDFromPathNonApp(t *testing.T) {
	// Path that's not inside a .app bundle
	bid := bundleIDFromPath("/usr/bin/curl")
	if bid != "" {
		t.Errorf("expected empty bundle ID for non-app path, got %s", bid)
	}
}

func TestBundleIDFromPathEmpty(t *testing.T) {
	bid := bundleIDFromPath("")
	if bid != "" {
		t.Errorf("expected empty bundle ID for empty path, got %s", bid)
	}
}

func TestAttributorStartStop(t *testing.T) {
	a := NewAttributor()
	a.Start()
	time.Sleep(10 * time.Millisecond)
	a.Stop()
	// Should not panic or hang
}

func TestMatchSocketMediumConfidence(t *testing.T) {
	a := NewAttributor()

	a.mu.Lock()
	a.sockets = []SocketInfo{
		{PID: 2222, Protocol: 6, LocalIP: "192.168.1.100", LocalPort: 54321, RemoteIP: "8.8.8.8", RemotePort: 80},
	}
	a.mu.Unlock()

	// Same local port and remote IP, but different remote port
	attr := a.matchSocket("TCP", "192.168.1.100", 54321, "8.8.8.8", 443)
	if attr.Confidence != ConfMedium {
		t.Errorf("expected MEDIUM confidence for local port + remote IP match, got %s", attr.Confidence)
	}
}
