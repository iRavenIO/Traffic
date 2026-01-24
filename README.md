# NetMap - Live Network Traffic World Map

A macOS developer tool that monitors outgoing network traffic in real time and renders destinations as live points on an interactive world map. See where your Mac is connecting to — instantly.

## Quick Start

```bash
# Clone
git clone https://github.com/iRavenIO/Traffic.git
cd Traffic

# Build
make build

# Run as daemon (recommended, binds to localhost:8945)
sudo ./build/netmap daemon

# Or install as LaunchAgent for auto-start on login
./build/netmap daemon install

# Open the dashboard
open http://127.0.0.1:8945
```

The GeoLite2-City.mmdb database is included in the repository.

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
- **Apps panel** (top-left): list of observed applications with connection counts
- **Stats panel** (top-right): total events, TCP/UDP counts, events/min, top 5 countries
- **Event log** (bottom): scrolling list of recent connections with protocol, IP, port, and location
- **Filters**: toggle TCP/UDP, filter by country code or specific port

Markers pulse when they appear and grow larger with more connections to the same location. After 5 minutes of inactivity, markers are removed automatically.

### Map Click-to-Filter

Click a marker (point) on the map to filter by that application:

- **Click a marker**: filters the map to show only that app's connections. A badge appears at the top of the map showing "Filter: AppName" with a dismiss button.
- **Click empty map area**: clears the filter and shows all apps again.
- **Click a different app's marker** while filtered: switches the filter to the newly clicked app.
- The filter badge's **x button** also clears the filter.
- If the filtered app has no active markers (all expired), a centered message shows "No points for AppName in last 5 minutes" while keeping the filter active until cleared.

The popup on each marker shows: app name, bundle ID, destination (country + ip:port + protocol), status (Allowed/Blocked), and timestamp.

## CLI Reference

### `netmap daemon`

Run as a long-running background service on `127.0.0.1:8945`. This is the recommended way to run NetMap.

```bash
sudo ./build/netmap daemon [flags]
```

| Flag | Default | Description |
|------|---------|-------------|
| `--port` | `8945` | Port to listen on (also via `NETMAP_PORT` env) |
| `--iface` | auto-detect (en0) | Network interface to capture on |
| `--ttl` | `5m` | How long markers stay on the map |
| `--dedup` | `3s` | Deduplication window for repeated connections |
| `--geoip` | `./GeoLite2-City.mmdb` | Path to MaxMind database file |
| `--anonymize` | `false` | Hide local source IP in logs and UI |
| `--db` | `./netmap.db` | Path to rules database |

The daemon:
- Binds exclusively to `127.0.0.1` (never `0.0.0.0`)
- Verifies the listener is loopback-only after binding
- Fails with a clear error if port 8945 is already in use (no auto-pick)
- Writes a PID file to `~/.netmap/netmap.pid`
- Logs to `~/.netmap/logs/daemon.log` with automatic rotation (10MB, 5 backups)
- Handles signals: `SIGINT`/`SIGTERM` for graceful shutdown, `SIGHUP` for rule reload

#### `netmap daemon install`

Install a macOS LaunchAgent so the daemon starts automatically on login.

```bash
./build/netmap daemon install
```

This creates `~/Library/LaunchAgents/com.netmap.daemon.plist` and loads it via `launchctl`.

#### `netmap daemon uninstall`

Remove the LaunchAgent and stop auto-starting.

```bash
./build/netmap daemon uninstall
```

#### `netmap daemon start` / `stop` / `restart`

Control the daemon via launchctl:

```bash
./build/netmap daemon start
./build/netmap daemon stop
./build/netmap daemon restart
```

#### `netmap daemon logs`

Tail the daemon log file.

```bash
./build/netmap daemon logs              # Last 50 lines
./build/netmap daemon logs --tail 100   # Last 100 lines
./build/netmap daemon logs -f           # Follow (live tail)
```

### `netmap status`

Show daemon status from a running instance.

```bash
./build/netmap status
```

Output:
```
Status:        ok
Bind Address:  127.0.0.1:8945
Started At:    2026-01-24T10:00:00Z
Uptime:        1h30m0s
Interface:     en0
Enforcement:   false
Active Events: 42
```

If the daemon is not running, prints "Daemon is not running."

### `netmap monitor`

Start packet capture and the web dashboard (foreground, standalone mode).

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
./build/netmap export --since 10m
```

| Flag | Default | Description |
|------|---------|-------------|
| `--since` | `10m` | How far back to export |
| `--http` | `127.0.0.1:8945` | Address of running instance |
| `--format` | `json` | Export format |

### `netmap apps`

List observed applications from a running instance.

```bash
./build/netmap apps
```

### `netmap enforce`

Start capture with Network Extension enforcement (requires the extension to be installed).

```bash
sudo ./build/netmap enforce [flags]
```

Same flags as `netmap monitor`.

### `netmap rules`

Manage traffic rules:

```bash
./build/netmap rules list
./build/netmap rules add --app com.apple.safari --mode deny-list --countries IR,CN
./build/netmap rules remove <rule-id>
```

### `netmap enforcement`

Toggle enforcement on or off:

```bash
./build/netmap enforcement on
./build/netmap enforcement off
```

## REST API

While the daemon (or monitor) is running, these endpoints are available:

| Endpoint | Description |
|----------|-------------|
| `GET /healthz` | Health check (always returns `{"status":"ok"}`) |
| `GET /status` | Daemon status (uptime, port, interface, active events) |
| `GET /api/events` | All active (non-expired) events as JSON |
| `GET /api/stats` | Current statistics (counts, top countries) |
| `GET /api/markers` | Aggregated markers (grouped by location) |
| `GET /api/apps` | Per-app statistics |
| `GET /api/rules` | List rules (POST to create) |
| `PUT /api/rules/{id}` | Update a rule |
| `DELETE /api/rules/{id}` | Delete a rule |
| `GET /api/enforcement` | Get enforcement status |
| `POST /api/enforcement/enable` | Enable enforcement |
| `POST /api/enforcement/disable` | Disable enforcement |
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
├── cmd/netmap/main.go           # CLI entry point (cobra commands)
├── internal/
│   ├── capture/capture.go       # libpcap packet capture + BPF filtering
│   ├── daemon/
│   │   ├── daemon.go            # Daemon lifecycle, startup, signal handling
│   │   ├── logger.go            # Structured logging with file rotation
│   │   ├── launchd.go           # LaunchAgent plist generation + launchctl
│   │   └── daemon_test.go       # Tests
│   ├── geoip/geoip.go           # MaxMind DB wrapper with caching
│   ├── netipc/                  # IPC between daemon and Network Extension
│   ├── procattr/                # Process attribution (PID -> app name/bundle)
│   ├── rules/
│   │   ├── engine.go            # Rules evaluation engine
│   │   ├── model.go             # Rule data structures
│   │   └── store.go             # SQLite-backed rule persistence
│   ├── store/
│   │   ├── event.go             # Event, Stats, AggregatedMarker types
│   │   └── store.go             # In-memory TTL store + pub/sub
│   └── web/
│       ├── server.go            # HTTP + WebSocket server + health/status
│       └── static/              # Embedded frontend assets
│           ├── index.html       # Dashboard page
│           ├── style.css        # Dark glassmorphism theme
│           └── app.js           # Leaflet map + WebSocket + app filtering
├── configs/
│   └── com.netmap.daemon.plist  # Reference LaunchAgent plist
├── extension/                   # macOS Network Extension (Swift)
├── GeoLite2-City.mmdb           # MaxMind GeoIP database (included)
├── Makefile                     # Build, test, run, daemon targets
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

### Daemon Mode (internal/daemon)

- Binds exclusively to `127.0.0.1:8945` with post-listen loopback verification
- Structured logging to `~/.netmap/logs/daemon.log` with 10MB rotation (5 backups)
- PID file at `~/.netmap/netmap.pid`
- Signal handling: SIGINT/SIGTERM for shutdown, SIGHUP for rule reload
- LaunchAgent integration: generates plist, controls via launchctl
- Starts all components: capture, store, rules, process attributor, IPC, web server

### Frontend (internal/web/static)

- Leaflet.js with OpenStreetMap tiles (CSS-inverted for dark theme)
- Pulsing circle markers sized by connection count
- Blue = TCP, Green = UDP, Red = Blocked
- Client-side TTL: markers removed after their expiration time
- **Click-to-filter**: click a marker to filter by app, click empty map to clear
- Filter badge: shows active app filter with dismiss button
- Apps panel: click any app to filter, with search
- Popups show: app name, bundle ID, destination, protocol, status, timestamp
- Filters: TCP/UDP toggle, country code input, port filter
- Event log: scrolling list of last 30 events
- App identity via `getAppKey()`: prefers bundle_id, falls back to process_name

## Makefile Targets

```bash
make build              # Build ./build/netmap
make run                # Build + sudo run (monitor mode)
make run-no-sudo        # Build + run without sudo (capture may fail)
make daemon             # Build + sudo run (daemon mode on :8945)
make daemon-install     # Install LaunchAgent for auto-start
make daemon-uninstall   # Remove LaunchAgent
make daemon-start       # Start daemon via launchctl
make daemon-stop        # Stop daemon via launchctl
make daemon-restart     # Restart daemon via launchctl
make daemon-logs        # Tail last 50 log lines
make daemon-logs-follow # Follow daemon logs (live tail)
make test               # Run tests with race detector
make test-cover         # Tests + HTML coverage report
make lint               # go vet + golangci-lint
make fmt                # go fmt
make clean              # Remove build artifacts
make list-ifaces        # Show network interfaces
make help               # Show all targets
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

- Ensure the daemon/server started (check `netmap status` or terminal output)
- Daemon default address is http://127.0.0.1:8945
- Monitor default address is http://127.0.0.1:8080
- Try a different port: `--port 9090` (daemon) or `--http 127.0.0.1:9090` (monitor)

### High CPU usage

If you're on a high-traffic network:
- Increase the dedup window: `--dedup 10s`
- The SYN-only TCP filter already minimizes overhead
- UDP-heavy workloads (DNS) are deduplicated per destination

## Security

- Dashboard binds to `127.0.0.1` only (never `0.0.0.0`, not exposed to LAN)
- Post-listen safety check: daemon verifies the listener is on a loopback address
- WebSocket origin check: rejects connections from non-localhost origins
- No packet payloads are captured or stored — only metadata (IPs, ports, timestamps)
- Daemon logs do not record individual IP addresses or packet data
- Use `--anonymize` to mask local IPs in terminal output and the dashboard
- The binary requires root only for the pcap capture privilege
- GeoIP database is read-only, never modified
- PID file and logs stored in `~/.netmap/` with restrictive permissions (0700/0600)

## Dependencies

| Package | Purpose |
|---------|---------|
| [google/gopacket](https://github.com/google/gopacket) | libpcap packet capture |
| [oschwald/maxminddb-golang](https://github.com/oschwald/maxminddb-golang) | MaxMind GeoIP database reader |
| [gorilla/websocket](https://github.com/gorilla/websocket) | WebSocket server |
| [spf13/cobra](https://github.com/spf13/cobra) | CLI framework |
| [google/uuid](https://github.com/google/uuid) | Unique event IDs |
| [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) | SQLite3 driver (pure Go) |
| [Leaflet.js](https://leafletjs.com/) | Map rendering (CDN) |
| [OpenStreetMap](https://www.openstreetmap.org/) | Map tiles |

## License

Internal tool for the BeIranVoice initiative. GeoLite2 data is provided by MaxMind under the [GeoLite2 EULA](https://www.maxmind.com/en/geolite2/eula).
