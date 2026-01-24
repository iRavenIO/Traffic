package store

import (
	"testing"
	"time"
)

func TestStoreAdd(t *testing.T) {
	s := New(5*time.Minute, 3*time.Second)
	defer s.Stop()

	e := &Event{
		ID:        "test-1",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "1.2.3.4",
		DstPort:   443,
		Country:   "US",
		Lat:       37.7749,
		Lon:       -122.4194,
		Key:       "TCP:1.2.3.4:443",
	}

	added := s.Add(e)
	if !added {
		t.Fatal("expected event to be added")
	}

	active := s.ActiveEvents()
	if len(active) != 1 {
		t.Fatalf("expected 1 active event, got %d", len(active))
	}
	if active[0].ID != "test-1" {
		t.Fatalf("expected event ID 'test-1', got '%s'", active[0].ID)
	}
}

func TestStoreDedup(t *testing.T) {
	s := New(5*time.Minute, 3*time.Second)
	defer s.Stop()

	e1 := &Event{
		ID:        "test-1",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "1.2.3.4",
		DstPort:   443,
		Key:       "TCP:1.2.3.4:443",
	}

	e2 := &Event{
		ID:        "test-2",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "1.2.3.4",
		DstPort:   443,
		Key:       "TCP:1.2.3.4:443",
	}

	s.Add(e1)
	added := s.Add(e2)
	if added {
		t.Fatal("expected duplicate to be rejected")
	}

	active := s.ActiveEvents()
	if len(active) != 1 {
		t.Fatalf("expected 1 active event, got %d", len(active))
	}
}

func TestStoreDedupDifferentKeys(t *testing.T) {
	s := New(5*time.Minute, 3*time.Second)
	defer s.Stop()

	e1 := &Event{
		ID:        "test-1",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "1.2.3.4",
		DstPort:   443,
		Key:       "TCP:1.2.3.4:443",
	}

	e2 := &Event{
		ID:        "test-2",
		Timestamp: time.Now(),
		Protocol:  "UDP",
		DstIP:     "8.8.8.8",
		DstPort:   53,
		Key:       "UDP:8.8.8.8:53",
	}

	s.Add(e1)
	added := s.Add(e2)
	if !added {
		t.Fatal("expected different key event to be added")
	}

	active := s.ActiveEvents()
	if len(active) != 2 {
		t.Fatalf("expected 2 active events, got %d", len(active))
	}
}

func TestStoreTTLExpiration(t *testing.T) {
	s := New(50*time.Millisecond, 1*time.Millisecond)
	defer s.Stop()

	e := &Event{
		ID:        "test-expire",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "1.2.3.4",
		DstPort:   443,
		Key:       "TCP:1.2.3.4:443",
	}

	s.Add(e)

	active := s.ActiveEvents()
	if len(active) != 1 {
		t.Fatalf("expected 1 active event, got %d", len(active))
	}

	// Wait for expiration
	time.Sleep(60 * time.Millisecond)

	active = s.ActiveEvents()
	if len(active) != 0 {
		t.Fatalf("expected 0 active events after TTL, got %d", len(active))
	}
}

func TestStoreStats(t *testing.T) {
	s := New(5*time.Minute, 1*time.Millisecond)
	defer s.Stop()

	events := []*Event{
		{ID: "1", Timestamp: time.Now(), Protocol: "TCP", DstIP: "1.1.1.1", DstPort: 443, Country: "US", CountryName: "United States", Key: "TCP:1.1.1.1:443"},
		{ID: "2", Timestamp: time.Now(), Protocol: "TCP", DstIP: "2.2.2.2", DstPort: 443, Country: "US", CountryName: "United States", Key: "TCP:2.2.2.2:443"},
		{ID: "3", Timestamp: time.Now(), Protocol: "UDP", DstIP: "8.8.8.8", DstPort: 53, Country: "US", CountryName: "United States", Key: "UDP:8.8.8.8:53"},
		{ID: "4", Timestamp: time.Now(), Protocol: "TCP", DstIP: "5.5.5.5", DstPort: 80, Country: "DE", CountryName: "Germany", Key: "TCP:5.5.5.5:80"},
	}

	for _, e := range events {
		s.Add(e)
	}

	stats := s.Stats()
	if stats.TotalEvents != 4 {
		t.Fatalf("expected 4 total events, got %d", stats.TotalEvents)
	}
	if stats.TCPCount != 3 {
		t.Fatalf("expected 3 TCP, got %d", stats.TCPCount)
	}
	if stats.UDPCount != 1 {
		t.Fatalf("expected 1 UDP, got %d", stats.UDPCount)
	}
	if len(stats.TopCountries) != 2 {
		t.Fatalf("expected 2 countries, got %d", len(stats.TopCountries))
	}
	if stats.TopCountries[0].Country != "US" || stats.TopCountries[0].Count != 3 {
		t.Fatalf("expected US with count 3 first, got %s with %d", stats.TopCountries[0].Country, stats.TopCountries[0].Count)
	}
}

func TestStoreAggregatedMarkers(t *testing.T) {
	s := New(5*time.Minute, 1*time.Millisecond)
	defer s.Stop()

	// Same location, different ports
	events := []*Event{
		{ID: "1", Timestamp: time.Now(), Protocol: "TCP", DstIP: "1.1.1.1", DstPort: 443, Lat: 37.77, Lon: -122.42, Country: "US", Key: "TCP:1.1.1.1:443"},
		{ID: "2", Timestamp: time.Now(), Protocol: "TCP", DstIP: "1.1.1.2", DstPort: 80, Lat: 37.77, Lon: -122.42, Country: "US", Key: "TCP:1.1.1.2:80"},
		{ID: "3", Timestamp: time.Now(), Protocol: "UDP", DstIP: "8.8.8.8", DstPort: 53, Lat: 40.71, Lon: -74.01, Country: "US", Key: "UDP:8.8.8.8:53"},
	}

	for _, e := range events {
		s.Add(e)
	}

	markers := s.AggregatedMarkers()
	if len(markers) != 2 {
		t.Fatalf("expected 2 markers (2 locations), got %d", len(markers))
	}

	// Find the marker with count 2
	var multi *AggregatedMarker
	for i := range markers {
		if markers[i].Count == 2 {
			multi = &markers[i]
			break
		}
	}
	if multi == nil {
		t.Fatal("expected one marker with count 2")
	}
	if multi.TCPCount != 2 {
		t.Fatalf("expected 2 TCP in aggregated marker, got %d", multi.TCPCount)
	}
}

func TestStoreSubscribe(t *testing.T) {
	s := New(5*time.Minute, 1*time.Millisecond)
	defer s.Stop()

	ch := s.Subscribe()
	defer s.Unsubscribe(ch)

	e := &Event{
		ID:        "sub-test",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "1.2.3.4",
		DstPort:   443,
		Key:       "TCP:1.2.3.4:443",
	}

	go s.Add(e)

	select {
	case received := <-ch:
		if received.ID != "sub-test" {
			t.Fatalf("expected event ID 'sub-test', got '%s'", received.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
}

func TestStoreEventsSince(t *testing.T) {
	s := New(5*time.Minute, 1*time.Millisecond)
	defer s.Stop()

	old := &Event{
		ID:        "old",
		Timestamp: time.Now().Add(-2 * time.Minute),
		Protocol:  "TCP",
		DstIP:     "1.1.1.1",
		DstPort:   443,
		Key:       "TCP:1.1.1.1:443",
	}
	// Manually set expiry so it's still active
	old.ExpiresAt = time.Now().Add(3 * time.Minute)

	recent := &Event{
		ID:        "recent",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "2.2.2.2",
		DstPort:   443,
		Key:       "TCP:2.2.2.2:443",
	}

	s.Add(old)
	s.Add(recent)

	events := s.EventsSince(1 * time.Minute)
	if len(events) != 1 {
		t.Fatalf("expected 1 event in last minute, got %d", len(events))
	}
	if events[0].ID != "recent" {
		t.Fatalf("expected 'recent' event, got '%s'", events[0].ID)
	}
}

func TestStoreCleanup(t *testing.T) {
	s := New(50*time.Millisecond, 1*time.Millisecond)
	defer s.Stop()

	e := &Event{
		ID:        "cleanup-test",
		Timestamp: time.Now(),
		Protocol:  "TCP",
		DstIP:     "1.2.3.4",
		DstPort:   443,
		Key:       "TCP:1.2.3.4:443",
	}
	s.Add(e)

	time.Sleep(60 * time.Millisecond)
	s.cleanup()

	s.mu.RLock()
	count := len(s.events)
	s.mu.RUnlock()

	if count != 0 {
		t.Fatalf("expected 0 events after cleanup, got %d", count)
	}
}
