package geoip

import (
	"fmt"
	"net"
	"sync"

	"github.com/oschwald/maxminddb-golang"
)

// Result contains GeoIP lookup results.
type Result struct {
	Country     string
	CountryName string
	City        string
	Region      string
	Lat         float64
	Lon         float64
	ASN         string
	Org         string
}

// DB wraps the MaxMind database with a cache.
type DB struct {
	reader *maxminddb.Reader
	cache  sync.Map // map[string]*Result
}

// maxmindRecord is the internal struct for parsing mmdb records.
type maxmindRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	Location struct {
		Latitude  float64 `maxminddb:"latitude"`
		Longitude float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
	Traits struct {
		AutonomousSystemNumber       uint   `maxminddb:"autonomous_system_number"`
		AutonomousSystemOrganization string `maxminddb:"autonomous_system_organization"`
	} `maxminddb:"traits"`
}

// Open loads a MaxMind database from the given path.
func Open(path string) (*DB, error) {
	reader, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open GeoIP database: %w", err)
	}
	return &DB{reader: reader}, nil
}

// Lookup resolves an IP address to geographic information.
// Returns a zero Result (with Country="XX") if the lookup fails.
func (db *DB) Lookup(ipStr string) *Result {
	// Check cache first
	if cached, ok := db.cache.Load(ipStr); ok {
		return cached.(*Result)
	}

	ip := net.ParseIP(ipStr)
	if ip == nil {
		r := &Result{Country: "XX", CountryName: "Unknown"}
		db.cache.Store(ipStr, r)
		return r
	}

	// Private/reserved IPs
	if isPrivate(ip) {
		r := &Result{Country: "LO", CountryName: "Local", Lat: 0, Lon: 0}
		db.cache.Store(ipStr, r)
		return r
	}

	var record maxmindRecord
	err := db.reader.Lookup(ip, &record)
	if err != nil || record.Country.ISOCode == "" {
		r := &Result{Country: "XX", CountryName: "Unknown"}
		db.cache.Store(ipStr, r)
		return r
	}

	result := &Result{
		Country:     record.Country.ISOCode,
		CountryName: record.Country.Names["en"],
		Lat:         record.Location.Latitude,
		Lon:         record.Location.Longitude,
	}

	if name, ok := record.City.Names["en"]; ok {
		result.City = name
	}
	if len(record.Subdivisions) > 0 {
		if name, ok := record.Subdivisions[0].Names["en"]; ok {
			result.Region = name
		}
	}
	if record.Traits.AutonomousSystemNumber > 0 {
		result.ASN = fmt.Sprintf("AS%d", record.Traits.AutonomousSystemNumber)
		result.Org = record.Traits.AutonomousSystemOrganization
	}

	db.cache.Store(ipStr, result)
	return result
}

// Close closes the underlying database.
func (db *DB) Close() error {
	if db.reader != nil {
		return db.reader.Close()
	}
	return nil
}

// isPrivate checks if an IP is in a private/reserved range.
func isPrivate(ip net.IP) bool {
	privateRanges := []struct {
		network *net.IPNet
	}{
		{mustParseCIDR("10.0.0.0/8")},
		{mustParseCIDR("172.16.0.0/12")},
		{mustParseCIDR("192.168.0.0/16")},
		{mustParseCIDR("127.0.0.0/8")},
		{mustParseCIDR("169.254.0.0/16")},
		{mustParseCIDR("::1/128")},
		{mustParseCIDR("fc00::/7")},
		{mustParseCIDR("fe80::/10")},
	}

	for _, r := range privateRanges {
		if r.network.Contains(ip) {
			return true
		}
	}
	return false
}

func mustParseCIDR(s string) *net.IPNet {
	_, network, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return network
}

// IsPrivateIP checks if an IP string is private (exported for use by capture).
func IsPrivateIP(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	return isPrivate(ip)
}
