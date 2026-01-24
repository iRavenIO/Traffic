# NetMap - Live Network Traffic World Map

A macOS developer tool that monitors outgoing network traffic in real time and renders destinations as live points on an interactive world map. See where your Mac is connecting to — instantly.

## Quick Start

```bash
# Clone
git clone https://github.com/iRavenIO/Traffic.git
cd Traffic

# Build
make build

# Run (requires sudo for packet capture)
sudo ./build/netmap monitor

# Open the dashboard
open http://127.0.0.1:8080
```

That's it. The GeoLite2-City.mmdb database is included in the repository.

## What It Does

When your Mac sends a network request (HTTP, DNS, WebSocket, anything), NetMap:

1. Captures the outbound packet via libpcap
2. Extracts the destination IP and port
3. Resolves the IP to a geographic location (country, city, lat/lon)
4. Pushes a live marker onto a world map in your browser
5. Keeps the marker visible for 5 minutes, then fades it out
6. Aggregates repeated connections to the same location (larger markers = more traffic)

## Screenshots / UI Behavior

The dashboard shows:
- **World map** (dark theme) with pulsing markers at destination locations
- **Stats panel** (top-right): total events, TCP/UDP counts, events/min, top 5 countries
- **Event log** (bottom): scrolling list of recent connections with protocol, IP, port, and location
- **Filters**: toggle TCP/UDP, filter by country code or specific port

Markers pulse when they appear and grow larger with more connections to the same location. After 5 minutes of inactivity, markers are removed automatically.

## CLI Reference

### `netmap monitor`

Start packet capture and the web dashboard.

```bash
sudo ./build/netmap monitor [flags]
```

| Flag | Default | Description |
|------|---------|-------------|
| `--iface` | auto-detect (en0) | Network interface to capture on |
| `--http` | `127.0.0.1:8080` | Dashboard listen address |
| `--ttl` | `5m` | How long markers stay on the map |
| `--dedup` | `3s` | Deduplication window for repeated connections |
| `--geoip` | `./GeoLite2-City.mmdb` | Path to MaxMind database file |
| `--anonymize` | `false` | Hide local source IP in logs and UI |

**Examples:**

```bash
# Default usage
sudo ./build/netmap monitor

# Custom interface and port
sudo ./build/netmap monitor --iface en1 --http 127.0.0.1:9090

# Longer TTL, tighter dedup
sudo ./build/netmap monitor --ttl 10m --dedup 5s

# Anonymize source IPs
sudo ./build/netmap monitor --anonymize
```

### `netmap list-ifaces`

Show available network interfaces and their IP addresses. Does not require root.

```bash
./build/netmap list-ifaces
```

Output:
```
Available network interfaces:

* en0        up|broadcast|multicast|running
             192.168.2.39/24
             fe80::43f:dcfb:46e:d6eb/64
  lo0        up|loopback|multicast|running
             127.0.0.1/8

* = default interface
```

### `netmap export`

Export events as JSON from a running NetMap instance.

```bash
./build/netmap export --since 10m --http 127.0.0.1:8080
```

| Flag | Default | Description |
|------|---------|-------------|
| `--since` | `10m` | How far back to export |
| `--http` | `127.0.0.1:8080` | Address of running NetMap instance |
| `--format` | `json` | Export format |

## REST API

While `netmap monitor` is running, these endpoints are available:

| Endpoint | Description |
|----------|-------------|
| `GET /api/events` | All active (non-expired) events as JSON |
| `GET /api/stats` | Current statistics (counts, top countries) |
| `GET /api/markers` | Aggregated markers (grouped by location) |
| `WS /ws` | WebSocket stream of real-time events and stats |

### WebSocket Message Types

```json
{"type": "event", "payload": { /* Event object */ }}
{"type": "stats", "payload": { /* Stats object */ }}
{"type": "init",  "payload": [ /* Initial marker list */ ]}
```

## Architecture

```
Traffic/
├── cmd/netmap/main.go           # CLI entry point (cobra)
├── internal/
│   ├── capture/capture.go       # libpcap packet capture + BPF filtering
│   ├── geoip/geoip.go           # MaxMind DB wrapper with caching
│   ├── store/
│   │   ├── event.go             # Event, Stats, AggregatedMarker types
│   │   └── store.go             # In-memory TTL store + pub/sub
│   └── web/
│       ├── server.go            # HTTP + WebSocket server
│       └── static/              # Embedded frontend assets
│           ├── index.html       # Dashboard page
│           ├── style.css        # Dark glassmorphism theme
│           └── app.js           # Leaflet map + WebSocket client
├── GeoLite2-City.mmdb           # MaxMind GeoIP database (included)
├── Makefile                     # Build, test, run targets
└── README.md
```

## How It Works

### Packet Capture (internal/capture)

- Uses `gopacket/pcap` (libpcap) with BPF filter: `(tcp or udp) and (ip or ip6)`
- Determines "outbound" by checking if source IP matches a local interface address
- Skips packets where destination is private/reserved (10.x, 192.168.x, 172.16-31.x, loopback, link-local)
- **TCP**: Only captures SYN packets (not SYN+ACK) to detect new connection initiations without logging every packet in a stream
- **UDP**: Captures all outgoing datagrams but relies on the store's deduplication to prevent noise

### GeoIP Resolution (internal/geoip)

- Loads MaxMind GeoLite2-City database via `oschwald/maxminddb-golang`
- Resolves: country (ISO + name), city, region, lat/lon, ASN, organization
- Caches all lookups in a `sync.Map` — repeated IPs are instant
- Handles IPv4 and IPv6
- Returns "Unknown" for IPs that can't be resolved (never crashes)

### TTL Store (internal/store)

- In-memory slice of events with configurable TTL (default 5 minutes)
- **Deduplication**: tracks `protocol:dstIP:dstPort` keys with a configurable window (default 3s). Same destination within the window is suppressed.
- **Cleanup**: background goroutine every 30s removes expired events and stale dedup entries
- **Pub/Sub**: subscribers receive new events via buffered channels with non-blocking sends (slow consumers are skipped)
- **Aggregation**: `AggregatedMarkers()` groups events by lat/lon for map display
- **Stats**: computes total counts, TCP/UDP split, top countries, events/min

### Web + WebSocket (internal/web)

- Go `net/http` server with embedded static files (`go:embed`)
- WebSocket via `gorilla/websocket`
- On connect: sends initial marker state + current stats
- Continuously: pushes each new event as it arrives, stats every 2 seconds
- Non-blocking broadcast: slow clients are skipped, never stalling capture
- Ping/pong keepalive every 30 seconds

### Frontend (internal/web/static)

- Leaflet.js with OpenStreetMap tiles (CSS-inverted for dark theme)
- Pulsing circle markers sized by connection count
- Blue = TCP, Green = UDP
- Client-side TTL: markers removed after their expiration time
- Popups show: location, IP, connection count, ports, ASN/org
- Filters: TCP/UDP toggle, country code input, port filter
- Event log: scrolling list of last 30 events

## Makefile Targets

```bash
make build          # Build ./build/netmap
make run            # Build + sudo run
make run-no-sudo    # Build + run without sudo (capture may fail)
make test           # Run tests with race detector
make test-cover     # Tests + HTML coverage report
make lint           # go vet + golangci-lint
make fmt            # go fmt
make clean          # Remove build artifacts
make list-ifaces    # Show network interfaces
make help           # Show all targets
```

## Terminal Output

While running, NetMap logs each new outbound connection:

```
┌─────────────────────────────────────────────┐
│           NetMap - Traffic Monitor           │
├─────────────────────────────────────────────┤
│  Interface:    en0                           │
│  Dashboard:    http://127.0.0.1:8080        │
│  TTL:          5m0s                          │
│  Dedup Window: 3s                            │
│  Privileges:   root (OK)                     │
├─────────────────────────────────────────────┤
│  Press Ctrl+C to stop                       │
└─────────────────────────────────────────────┘

TCP 192.168.2.39:54233 -> 142.250.74.78:443 US (Mountain View)
UDP 192.168.2.39:61234 -> 8.8.8.8:53 US (Ashburn)
TCP 192.168.2.39:55012 -> 104.18.32.7:443 US (San Francisco)
TCP 192.168.2.39:55100 -> 151.101.1.140:443 US (San Francisco)
```

## Prerequisites

- **macOS** (tested on macOS 14+, Apple Silicon and Intel)
- **Go 1.21+** (for building from source)
- **libpcap** (included with macOS via Xcode Command Line Tools)
- **Root privileges** (`sudo`) for packet capture

## Troubleshooting

### "Permission denied" or no packets captured

Packet capture on macOS requires root:
```bash
sudo ./build/netmap monitor
```

### Wrong interface detected

List interfaces and specify the correct one:
```bash
./build/netmap list-ifaces
sudo ./build/netmap monitor --iface en1
```

### No markers appearing on the map

- Check terminal for logged connections — if nothing appears, the interface may be wrong
- Private/local destinations (10.x, 192.168.x, 172.16-31.x) are filtered out by design
- The dedup window (default 3s) suppresses repeated connections to the same destination
- Verify the GeoIP database exists: `ls -la GeoLite2-City.mmdb`

### GeoIP database errors

The database is included in this repository. If missing:
```bash
curl -sSL "https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-City.mmdb" -o GeoLite2-City.mmdb
```

Or register at https://www.maxmind.com/en/geolite2/signup for an official copy.

### Dashboard not loading

- Ensure the server started (check terminal for "Dashboard available at" message)
- Default address is http://127.0.0.1:8080
- Try a different port: `--http 127.0.0.1:9090`

### High CPU usage

If you're on a high-traffic network:
- Increase the dedup window: `--dedup 10s`
- The SYN-only TCP filter already minimizes overhead
- UDP-heavy workloads (DNS) are deduplicated per destination

## Security

- Dashboard binds to `127.0.0.1` only (not exposed to LAN)
- No packet payloads are captured or stored — only metadata (IPs, ports, timestamps)
- Use `--anonymize` to mask local IPs in terminal output and the dashboard
- The binary requires root only for the pcap capture privilege
- GeoIP database is read-only, never modified

## Dependencies

| Package | Purpose |
|---------|---------|
| [google/gopacket](https://github.com/google/gopacket) | libpcap packet capture |
| [oschwald/maxminddb-golang](https://github.com/oschwald/maxminddb-golang) | MaxMind GeoIP database reader |
| [gorilla/websocket](https://github.com/gorilla/websocket) | WebSocket server |
| [spf13/cobra](https://github.com/spf13/cobra) | CLI framework |
| [google/uuid](https://github.com/google/uuid) | Unique event IDs |
| [Leaflet.js](https://leafletjs.com/) | Map rendering (CDN) |
| [OpenStreetMap](https://www.openstreetmap.org/) | Map tiles |

## License

Internal tool for the BeIranVoice initiative. GeoLite2 data is provided by MaxMind under the [GeoLite2 EULA](https://www.maxmind.com/en/geolite2/eula).
