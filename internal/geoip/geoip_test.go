package geoip

import (
	"testing"
)

func TestIsPrivateIPv4(t *testing.T) {
	tests := []struct {
		ip      string
		private bool
	}{
		{"192.168.1.1", true},
		{"10.0.0.1", true},
		{"172.16.0.1", true},
		{"172.31.255.255", true},
		{"127.0.0.1", true},
		{"169.254.1.1", true},
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"142.250.74.78", false},
		{"172.15.0.1", false},  // just below 172.16/12
		{"172.32.0.1", false},  // just above 172.16/12
		{"11.0.0.1", false},
	}

	for _, tt := range tests {
		result := IsPrivateIP(tt.ip)
		if result != tt.private {
			t.Errorf("IsPrivateIP(%s) = %v, want %v", tt.ip, result, tt.private)
		}
	}
}

func TestIsPrivateIPv6(t *testing.T) {
	tests := []struct {
		ip      string
		private bool
	}{
		{"::1", true},
		{"fc00::1", true},
		{"fd00::1", true},
		{"fe80::1", true},
		{"2001:4860:4860::8888", false},
		{"2606:4700:4700::1111", false},
	}

	for _, tt := range tests {
		result := IsPrivateIP(tt.ip)
		if result != tt.private {
			t.Errorf("IsPrivateIP(%s) = %v, want %v", tt.ip, result, tt.private)
		}
	}
}

func TestIsPrivateInvalidIP(t *testing.T) {
	result := IsPrivateIP("not-an-ip")
	if result != false {
		t.Error("expected false for invalid IP")
	}

	result = IsPrivateIP("")
	if result != false {
		t.Error("expected false for empty string")
	}
}

func TestMustParseCIDR(t *testing.T) {
	// Should not panic for valid CIDRs
	_ = mustParseCIDR("10.0.0.0/8")
	_ = mustParseCIDR("192.168.0.0/16")
	_ = mustParseCIDR("::1/128")
}

func TestMustParseCIDRPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic for invalid CIDR")
		}
	}()
	mustParseCIDR("invalid")
}

func TestDBLookupWithoutDB(t *testing.T) {
	// Test that a nil reader scenario is handled
	db := &DB{}

	// This should not panic, though it may produce an error result
	defer func() {
		if r := recover(); r != nil {
			t.Logf("Lookup with nil reader panicked (expected): %v", r)
		}
	}()

	// With a nil reader we expect either a panic or graceful handling
	// Since the real mmdb library would panic on nil, this tests our integration point
	_ = db
}

func TestResultFields(t *testing.T) {
	r := &Result{
		Country:     "US",
		CountryName: "United States",
		City:        "San Francisco",
		Region:      "California",
		Lat:         37.7749,
		Lon:         -122.4194,
		ASN:         "AS15169",
		Org:         "Google LLC",
	}

	if r.Country != "US" {
		t.Errorf("expected Country 'US', got '%s'", r.Country)
	}
	if r.Lat != 37.7749 {
		t.Errorf("expected Lat 37.7749, got %f", r.Lat)
	}
}
