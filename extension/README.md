# NetMap Network Extension

macOS Network Extension for per-app country-based traffic filtering.

## Architecture

```
NetMapApp (Container App)
├── Installs/removes the system extension
├── Displays extension status
└── Requires: com.apple.developer.system-extension.install entitlement

NetMapFilterExtension (Network Extension)
├── NEFilterDataProvider subclass
├── Evaluates rules from shared App Group container
├── Reports events via Unix socket
└── Requires: com.apple.developer.networking.networkextension entitlement
```

## Communication with Go Daemon

```
Go Daemon                     Network Extension
    │                               │
    │ ── writes rules.json ──────► │ (file watch, reload)
    │                               │
    │ ◄── events.sock (JSON/line)── │ (flow decisions)
    │                               │
    │ ── copies GeoLite2.mmdb ───► │ (shared container)
```

Shared location: `~/Library/Group Containers/group.io.iraven.netmap/`

## Prerequisites

- macOS 12.0+
- Xcode 14+
- Apple Developer account with:
  - System Extension entitlement
  - Network Extension (Content Filter) entitlement
  - App Groups capability

## Building

### Using Xcode

1. Open `NetMapFilter.xcodeproj` in Xcode
2. Set your development team in both targets
3. Build the `NetMapApp` scheme

### Using Command Line

```bash
make build-extension
```

## Installation

1. Build the app
2. Run `NetMapApp.app`
3. Click "Install Extension"
4. Approve in System Settings > Privacy & Security > Network Extensions
5. The extension is now active

## Development Notes

### Signing Requirements

Both the app and extension require specific entitlements:

**Container App:**
- `com.apple.developer.system-extension.install`
- `com.apple.security.application-groups` (group.io.iraven.netmap)

**Network Extension:**
- `com.apple.developer.networking.networkextension` (content-filter-provider)
- `com.apple.security.application-groups` (group.io.iraven.netmap)

### Debugging

- Extension logs: `log stream --predicate 'subsystem == "io.iraven.netmap.filter"'`
- SIP must be disabled for unsigned extensions during development
- Use `systemextensionsctl list` to check extension status

### File Structure

```
extension/
├── NetMapApp/                    # Container app
│   ├── AppDelegate.swift
│   ├── ContentView.swift         # SwiftUI: install/remove UI
│   ├── ExtensionManager.swift    # OSSystemExtensionRequest handling
│   ├── Info.plist
│   └── NetMapApp.entitlements
├── NetMapFilterExtension/        # Network Extension
│   ├── FilterDataProvider.swift  # NEFilterDataProvider: flow handling
│   ├── RuleManager.swift         # Loads & evaluates rules.json
│   ├── GeoIPLookup.swift         # MMDB reader for country lookup
│   ├── EventReporter.swift       # Reports events via Unix socket
│   ├── Info.plist
│   └── NetMapFilterExtension.entitlements
├── Shared/
│   ├── Constants.swift           # App Group ID, file names
│   └── EventModel.swift          # Shared Codable types
└── README.md
```
