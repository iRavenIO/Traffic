package store

import (
	"sort"
	"sync"
	"time"
)

// Store holds events in memory with TTL-based expiration.
type Store struct {
	mu     sync.RWMutex
	events []*Event
	ttl    time.Duration

	// Deduplication: key -> last seen time
	dedup    map[string]time.Time
	dedupWin time.Duration

	// Subscribers for new events
	subsMu sync.RWMutex
	subs   []chan *Event

	// Enforcement state
	enforcementOn bool

	stopCh chan struct{}
}

// New creates a new Store with given TTL and dedup window.
func New(ttl, dedupWindow time.Duration) *Store {
	s := &Store{
		events:   make([]*Event, 0, 1024),
		ttl:      ttl,
		dedup:    make(map[string]time.Time),
		dedupWin: dedupWindow,
		subs:     make([]chan *Event, 0),
		stopCh:   make(chan struct{}),
	}
	go s.cleanupLoop()
	return s
}

// Add inserts an event if it passes deduplication.
// Returns true if the event was added (not a duplicate).
func (s *Store) Add(e *Event) bool {
	s.mu.Lock()

	// Dedup check
	if lastSeen, ok := s.dedup[e.Key]; ok {
		if time.Since(lastSeen) < s.dedupWin {
			s.mu.Unlock()
			return false
		}
	}

	e.ExpiresAt = e.Timestamp.Add(s.ttl)
	s.dedup[e.Key] = e.Timestamp
	s.events = append(s.events, e)
	s.mu.Unlock()

	// Notify subscribers (non-blocking)
	s.subsMu.RLock()
	for _, ch := range s.subs {
		select {
		case ch <- e:
		default:
			// slow consumer, skip
		}
	}
	s.subsMu.RUnlock()

	return true
}

// Subscribe returns a channel that receives new events.
func (s *Store) Subscribe() chan *Event {
	ch := make(chan *Event, 256)
	s.subsMu.Lock()
	s.subs = append(s.subs, ch)
	s.subsMu.Unlock()
	return ch
}

// Unsubscribe removes a subscriber channel.
func (s *Store) Unsubscribe(ch chan *Event) {
	s.subsMu.Lock()
	defer s.subsMu.Unlock()
	for i, sub := range s.subs {
		if sub == ch {
			s.subs = append(s.subs[:i], s.subs[i+1:]...)
			close(ch)
			return
		}
	}
}

// ActiveEvents returns all non-expired events.
func (s *Store) ActiveEvents() []*Event {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	result := make([]*Event, 0, len(s.events))
	for _, e := range s.events {
		if e.ExpiresAt.After(now) {
			result = append(result, e)
		}
	}
	return result
}

// EventsSince returns events from the given duration ago.
func (s *Store) EventsSince(d time.Duration) []*Event {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cutoff := time.Now().Add(-d)
	result := make([]*Event, 0)
	for _, e := range s.events {
		if e.Timestamp.After(cutoff) {
			result = append(result, e)
		}
	}
	return result
}

// SetEnforcement sets the enforcement state.
func (s *Store) SetEnforcement(on bool) {
	s.mu.Lock()
	s.enforcementOn = on
	s.mu.Unlock()
}

// GetEnforcement returns the enforcement state.
func (s *Store) GetEnforcement() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enforcementOn
}

// Stats computes aggregate statistics for active events.
func (s *Store) Stats() Stats {
	active := s.ActiveEvents()

	s.mu.RLock()
	enfOn := s.enforcementOn
	s.mu.RUnlock()

	stats := Stats{
		TotalEvents:   len(active),
		EnforcementOn: enfOn,
	}

	countryMap := make(map[string]*CountryStat)
	appMap := make(map[string]*AppStat)

	for _, e := range active {
		switch e.Protocol {
		case "TCP":
			stats.TCPCount++
		case "UDP":
			stats.UDPCount++
		}

		if e.Action == "DROP" {
			stats.BlockedCount++
		}

		if cs, ok := countryMap[e.Country]; ok {
			cs.Count++
		} else {
			countryMap[e.Country] = &CountryStat{
				Country:     e.Country,
				CountryName: e.CountryName,
				Count:       1,
			}
		}

		// Track per-app stats
		appKey := e.BundleID
		if appKey == "" {
			appKey = e.ProcessName
		}
		if appKey != "" {
			if as, ok := appMap[appKey]; ok {
				as.Count++
				if e.Action == "DROP" {
					as.Blocked++
				}
			} else {
				blocked := 0
				if e.Action == "DROP" {
					blocked = 1
				}
				appMap[appKey] = &AppStat{
					AppName:  e.ProcessName,
					BundleID: e.BundleID,
					Count:    1,
					Blocked:  blocked,
				}
			}
		}
	}

	// Top countries
	countries := make([]CountryStat, 0, len(countryMap))
	for _, cs := range countryMap {
		countries = append(countries, *cs)
	}
	sort.Slice(countries, func(i, j int) bool {
		return countries[i].Count > countries[j].Count
	})
	if len(countries) > 5 {
		countries = countries[:5]
	}
	stats.TopCountries = countries

	// Top apps
	apps := make([]AppStat, 0, len(appMap))
	for _, as := range appMap {
		apps = append(apps, *as)
	}
	sort.Slice(apps, func(i, j int) bool {
		return apps[i].Count > apps[j].Count
	})
	if len(apps) > 10 {
		apps = apps[:10]
	}
	stats.TopApps = apps

	// Events per minute
	if len(active) > 0 && s.ttl > 0 {
		minutes := s.ttl.Minutes()
		if minutes > 0 {
			stats.EventsPerMin = float64(len(active)) / minutes
		}
	}

	return stats
}

// AppStats returns per-app statistics for all active events.
func (s *Store) AppStats() []AppStat {
	active := s.ActiveEvents()
	appMap := make(map[string]*AppStat)

	for _, e := range active {
		appKey := e.BundleID
		if appKey == "" {
			appKey = e.ProcessName
		}
		if appKey == "" {
			appKey = "unknown"
		}

		if as, ok := appMap[appKey]; ok {
			as.Count++
			if e.Action == "DROP" {
				as.Blocked++
			}
			// Track top countries
			found := false
			for _, c := range as.TopCountries {
				if c == e.Country {
					found = true
					break
				}
			}
			if !found && len(as.TopCountries) < 3 {
				as.TopCountries = append(as.TopCountries, e.Country)
			}
		} else {
			blocked := 0
			if e.Action == "DROP" {
				blocked = 1
			}
			appMap[appKey] = &AppStat{
				AppName:      e.ProcessName,
				BundleID:     e.BundleID,
				Count:        1,
				Blocked:      blocked,
				TopCountries: []string{e.Country},
			}
		}
	}

	result := make([]AppStat, 0, len(appMap))
	for _, as := range appMap {
		result = append(result, *as)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Count > result[j].Count
	})
	return result
}

// AggregatedMarkers returns markers aggregated by location.
func (s *Store) AggregatedMarkers() []AggregatedMarker {
	active := s.ActiveEvents()

	// Group by rounded lat/lon (to 2 decimal places for clustering)
	type locKey struct {
		lat, lon float64
	}
	groups := make(map[locKey]*AggregatedMarker)

	for _, e := range active {
		key := locKey{lat: e.Lat, lon: e.Lon}
		appKey := e.BundleID
		if appKey == "" {
			appKey = e.ProcessName
		}
		if m, ok := groups[key]; ok {
			m.Count++
			if e.Protocol == "TCP" {
				m.TCPCount++
			} else {
				m.UDPCount++
			}
			if e.Action == "DROP" {
				m.BlockedCount++
			}
			if e.Timestamp.After(m.LastSeen) {
				m.LastSeen = e.Timestamp
				m.ExpiresAt = e.ExpiresAt
				m.AppName = e.ProcessName
				m.Action = e.Action
			}
			// Track unique app names for this location
			if appKey != "" {
				found := false
				for _, a := range m.AppNames {
					if a == appKey {
						found = true
						break
					}
				}
				if !found {
					m.AppNames = append(m.AppNames, appKey)
				}
			}
			// Add port if not already present (keep first 10)
			if len(m.Ports) < 10 {
				found := false
				for _, p := range m.Ports {
					if p == e.DstPort {
						found = true
						break
					}
				}
				if !found {
					m.Ports = append(m.Ports, e.DstPort)
				}
			}
		} else {
			tcp, udp := 0, 0
			if e.Protocol == "TCP" {
				tcp = 1
			} else {
				udp = 1
			}
			blocked := 0
			if e.Action == "DROP" {
				blocked = 1
			}
			var appNames []string
			if appKey != "" {
				appNames = []string{appKey}
			}
			groups[key] = &AggregatedMarker{
				Lat:          e.Lat,
				Lon:          e.Lon,
				Country:      e.Country,
				CountryName:  e.CountryName,
				City:         e.City,
				Count:        1,
				TCPCount:     tcp,
				UDPCount:     udp,
				BlockedCount: blocked,
				LastSeen:     e.Timestamp,
				ExpiresAt:    e.ExpiresAt,
				Ports:        []uint16{e.DstPort},
				AppName:      e.ProcessName,
				AppNames:     appNames,
				Action:       e.Action,
			}
		}
	}

	result := make([]AggregatedMarker, 0, len(groups))
	for _, m := range groups {
		result = append(result, *m)
	}
	return result
}

// cleanup removes expired events and stale dedup entries.
func (s *Store) cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()

	// Remove expired events
	kept := s.events[:0]
	for _, e := range s.events {
		if e.ExpiresAt.After(now) {
			kept = append(kept, e)
		}
	}
	s.events = kept

	// Clean dedup map
	for key, ts := range s.dedup {
		if now.Sub(ts) > s.dedupWin*2 {
			delete(s.dedup, key)
		}
	}
}

func (s *Store) cleanupLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.cleanup()
		case <-s.stopCh:
			return
		}
	}
}

// Stop halts the cleanup goroutine.
func (s *Store) Stop() {
	close(s.stopCh)
}
