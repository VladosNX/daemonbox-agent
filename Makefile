.PHONY: build clean test install uninstall run

# Binary name
BINARY = daemonbox-agent

# Build directory
BUILD_DIR = build

# Default build (current OS/arch)
build:
	@mkdir -p $(BUILD_DIR)
	go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY) ./cmd/$(BINARY)
	@echo "✓ Built $(BUILD_DIR)/$(BINARY)"

# Cross-compile for common targets
build-all: build-linux-amd64 build-linux-arm64 build-linux-arm build-linux-386

build-linux-amd64:
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY)-linux-amd64 ./cmd/$(BINARY)
	@echo "✓ Built $(BUILD_DIR)/$(BINARY)-linux-amd64"

build-linux-arm64:
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY)-linux-arm64 ./cmd/$(BINARY)
	@echo "✓ Built $(BUILD_DIR)/$(BINARY)-linux-arm64"

build-linux-arm:
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm GOARM=6 go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY)-linux-arm ./cmd/$(BINARY)
	@echo "✓ Built $(BUILD_DIR)/$(BINARY)-linux-arm (ARMv6)"

build-linux-386:
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=386 go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY)-linux-386 ./cmd/$(BINARY)
	@echo "✓ Built $(BUILD_DIR)/$(BINARY)-linux-386"

# Install system-wide
install: build
	sudo install -m 755 $(BUILD_DIR)/$(BINARY) /usr/local/bin/$(BINARY)
	@echo "✓ Installed /usr/local/bin/$(BINARY)"

# Uninstall
uninstall:
	sudo rm -f /usr/local/bin/$(BINARY)
	sudo rm -f /etc/systemd/system/$(BINARY).service
	@echo "✓ Removed $(BINARY)"

# Create config directory and example config
install-config:
	sudo mkdir -p /etc/daemonbox-agent
	@if [ ! -f /etc/daemonbox-agent/daemonbox-agent.conf ]; then \
		sudo cp daemonbox-agent.conf.example /etc/daemonbox-agent/daemonbox-agent.conf; \
		sudo chmod 600 /etc/daemonbox-agent/daemonbox-agent.conf; \
		echo "✓ Created /etc/daemonbox-agent/daemonbox-agent.conf — EDIT THE AUTH TOKEN"; \
	else \
		echo "→ /etc/daemonbox-agent/daemonbox-agent.conf already exists, not overwritten"; \
	fi

# Install systemd service
install-service:
	sudo cp daemonbox-agent.service /etc/systemd/system/daemonbox-agent.service
	sudo systemctl daemon-reload
	@echo "✓ Installed systemd service"

# Enable and start the service
enable:
	sudo systemctl enable daemonbox-agent
	sudo systemctl start daemonbox-agent
	@echo "✓ Service enabled and started"

# Full installation
install-full: build install install-config install-service
	@echo ""
	@echo "╔═══════════════════════════════════════════════════════════╗"
	@echo "║  daemonbox-agent installed                               ║"
	@echo "║                                                          ║"
	@echo "║  1. Edit /etc/daemonbox-agent/daemonbox-agent.conf       ║"
	@echo "║     and set a secure auth_token                          ║"
	@echo "║  2. Run: sudo systemctl start daemonbox-agent           ║"
	@echo "║  3. Check: sudo systemctl status daemonbox-agent        ║"
	@echo "╚═══════════════════════════════════════════════════════════╝"

# Status
status:
	sudo systemctl status daemonbox-agent

# Service log
logs:
	sudo journalctl -u daemonbox-agent -f

# Run directly (for development, not as a service)
run:
	go run ./cmd/$(BINARY) -config daemonbox-agent.conf.example

# Run tests
test:
	go test -v -race -count=1 ./...

# Clean
clean:
	rm -rf $(BUILD_DIR)
	@echo "✓ Cleaned build artifacts"
