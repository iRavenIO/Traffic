BINARY := netmap
BUILD_DIR := ./build
GEOIP_DB := GeoLite2-City.mmdb
EXTENSION_DIR := ./extension

.PHONY: build run test lint clean setup help build-extension install-extension build-all \
       daemon daemon-install daemon-uninstall daemon-start daemon-stop daemon-restart daemon-logs daemon-logs-follow

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

build: ## Build the netmap binary
	go build -o $(BUILD_DIR)/$(BINARY) ./cmd/netmap

build-all: build build-extension ## Build Go binary and Swift extension

run: build ## Build and run with sudo (observe mode)
	sudo $(BUILD_DIR)/$(BINARY) monitor

run-enforce: build ## Build and run with sudo (enforce mode)
	sudo $(BUILD_DIR)/$(BINARY) enforce

run-no-sudo: build ## Build and run without sudo (may fail capture)
	$(BUILD_DIR)/$(BINARY) monitor

test: ## Run tests
	go test -v -race ./internal/...

test-cover: ## Run tests with coverage
	go test -v -race -coverprofile=coverage.out ./internal/...
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

lint: ## Run linters
	go vet ./...
	@which golangci-lint > /dev/null 2>&1 && golangci-lint run || echo "golangci-lint not installed, skipping"

fmt: ## Format code
	go fmt ./...

clean: ## Clean build artifacts
	rm -rf $(BUILD_DIR) coverage.out coverage.html netmap.db

list-ifaces: build ## List network interfaces
	$(BUILD_DIR)/$(BINARY) list-ifaces

build-extension: ## Build the macOS Network Extension (requires Xcode)
	@if [ -d "$(EXTENSION_DIR)/NetMapFilter.xcodeproj" ]; then \
		xcodebuild -project $(EXTENSION_DIR)/NetMapFilter.xcodeproj \
			-scheme NetMapApp \
			-configuration Release \
			-derivedDataPath $(BUILD_DIR)/extension \
			build; \
	else \
		echo "Extension project not found. Run 'make setup-extension' first or open extension/ in Xcode."; \
	fi

install-extension: build-extension ## Install the Network Extension (requires approval)
	@echo "To install the extension:"
	@echo "1. Open the built app from $(BUILD_DIR)/extension/Build/Products/Release/NetMapApp.app"
	@echo "2. Click 'Install Extension' in the app"
	@echo "3. Approve in System Settings > Privacy & Security"

rules-list: build ## List traffic rules
	$(BUILD_DIR)/$(BINARY) rules list

rules-add: build ## Add a rule (use ARGS, e.g. make rules-add ARGS="--app com.apple.safari --mode deny-list --countries IR,CN")
	$(BUILD_DIR)/$(BINARY) rules add $(ARGS)

enforcement-on: build ## Enable enforcement
	$(BUILD_DIR)/$(BINARY) enforcement on

enforcement-off: build ## Disable enforcement
	$(BUILD_DIR)/$(BINARY) enforcement off

apps: build ## List observed applications (requires running instance)
	$(BUILD_DIR)/$(BINARY) apps

status: build ## Show status (requires running instance)
	$(BUILD_DIR)/$(BINARY) status

setup: ## Download GeoLite2 database (requires MAXMIND_LICENSE_KEY env var)
	@if [ -z "$(MAXMIND_LICENSE_KEY)" ]; then \
		echo "Error: Set MAXMIND_LICENSE_KEY environment variable"; \
		echo "Get a free key at: https://www.maxmind.com/en/geolite2/signup"; \
		exit 1; \
	fi
	curl -sSL "https://download.maxmind.com/app/geoip_download?edition_id=GeoLite2-City&license_key=$(MAXMIND_LICENSE_KEY)&suffix=tar.gz" | tar xz --strip-components=1 -C . --include='*/*.mmdb'
	@echo "Downloaded $(GEOIP_DB)"

daemon: build ## Run daemon in foreground
	sudo $(BUILD_DIR)/$(BINARY) daemon

daemon-install: build ## Install LaunchAgent for daemon auto-start
	$(BUILD_DIR)/$(BINARY) daemon install

daemon-uninstall: build ## Remove LaunchAgent
	$(BUILD_DIR)/$(BINARY) daemon uninstall

daemon-start: build ## Start daemon via launchctl
	$(BUILD_DIR)/$(BINARY) daemon start

daemon-stop: build ## Stop daemon via launchctl
	$(BUILD_DIR)/$(BINARY) daemon stop

daemon-restart: build ## Restart daemon via launchctl
	$(BUILD_DIR)/$(BINARY) daemon restart

daemon-logs: build ## Tail daemon logs
	$(BUILD_DIR)/$(BINARY) daemon logs --tail 50

daemon-logs-follow: build ## Follow daemon logs
	$(BUILD_DIR)/$(BINARY) daemon logs -f

quick-start: build ## Quick start: build and show usage
	@echo ""
	@echo "=== NetMap Quick Start ==="
	@echo ""
	@echo "1. Get GeoIP database:"
	@echo "   make setup MAXMIND_LICENSE_KEY=your_key"
	@echo "   (or download GeoLite2-City.mmdb manually)"
	@echo ""
	@echo "2. Run (observe-only, with process attribution):"
	@echo "   sudo $(BUILD_DIR)/$(BINARY) monitor"
	@echo ""
	@echo "3. Run (with enforcement, requires Network Extension):"
	@echo "   sudo $(BUILD_DIR)/$(BINARY) enforce"
	@echo ""
	@echo "4. Open dashboard:"
	@echo "   http://127.0.0.1:8080"
	@echo ""
	@echo "5. Manage rules:"
	@echo "   $(BUILD_DIR)/$(BINARY) rules add --app '*' --mode deny-list --countries IR --priority 10"
	@echo "   $(BUILD_DIR)/$(BINARY) rules list"
	@echo "   $(BUILD_DIR)/$(BINARY) enforcement on"
	@echo ""
