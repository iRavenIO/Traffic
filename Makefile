BINARY := netmap
BUILD_DIR := ./build
GEOIP_DB := GeoLite2-City.mmdb

.PHONY: build run test lint clean setup help

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-15s\033[0m %s\n", $$1, $$2}'

build: ## Build the netmap binary
	go build -o $(BUILD_DIR)/$(BINARY) ./cmd/netmap

run: build ## Build and run with sudo
	sudo $(BUILD_DIR)/$(BINARY) monitor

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
	rm -rf $(BUILD_DIR) coverage.out coverage.html

list-ifaces: build ## List network interfaces
	$(BUILD_DIR)/$(BINARY) list-ifaces

setup: ## Download GeoLite2 database (requires MAXMIND_LICENSE_KEY env var)
	@if [ -z "$(MAXMIND_LICENSE_KEY)" ]; then \
		echo "Error: Set MAXMIND_LICENSE_KEY environment variable"; \
		echo "Get a free key at: https://www.maxmind.com/en/geolite2/signup"; \
		exit 1; \
	fi
	curl -sSL "https://download.maxmind.com/app/geoip_download?edition_id=GeoLite2-City&license_key=$(MAXMIND_LICENSE_KEY)&suffix=tar.gz" | tar xz --strip-components=1 -C . --include='*/*.mmdb'
	@echo "Downloaded $(GEOIP_DB)"

quick-start: build ## Quick start: build and show usage
	@echo ""
	@echo "=== NetMap Quick Start ==="
	@echo ""
	@echo "1. Get GeoIP database:"
	@echo "   make setup MAXMIND_LICENSE_KEY=your_key"
	@echo "   (or download GeoLite2-City.mmdb manually)"
	@echo ""
	@echo "2. Run:"
	@echo "   sudo $(BUILD_DIR)/$(BINARY) monitor"
	@echo ""
	@echo "3. Open dashboard:"
	@echo "   http://127.0.0.1:8080"
	@echo ""
