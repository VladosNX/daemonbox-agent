// Package config handles daemonbox-agent configuration loading from files and environment variables.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds the full daemonbox-agent configuration.
type Config struct {
	// BindAddress is the IP:port the HTTP server listens on (default "127.0.0.1:8443").
	// Deprecated: use SocketType + SocketAddress instead.
	BindAddress string `json:"bind_address"`

	// SocketType is the transport protocol: "tcp" or "unix" (default).
	SocketType string `json:"socket_type"`
	// SocketAddress is the address to listen on.
	//   TCP:  "host:port" (default "127.0.0.1:8443")
	//   UNIX: "/path/to/socket" (default "/var/run/daemonbox/agent.sock")
	SocketAddress string `json:"socket_address"`
	// SocketMode is the file permission mode for UNIX sockets (default "0660").
	SocketMode string `json:"socket_mode"`

	// AuthToken is the shared secret required by every API request (X-DAEMONBOX-TOKEN).
	AuthToken string `json:"auth_token"`
	// AllowedPaths is the allowlist of directory prefixes for filesystem operations.
	AllowedPaths []string `json:"allowed_paths"`
	// LogFormat controls structured log output: "text" or "json" (default "text").
	LogFormat string `json:"log_format"`
	// LogLevel controls log verbosity: "debug", "info", "warn", "error" (default "info").
	LogLevel string `json:"log_level"`
}

// Load reads configuration from the given file path, then overlays environment variables.
// Config file is optional; missing file is not an error.
func Load(configPath string) (*Config, error) {
	cfg := Default()

	if configPath != "" {
		if err := cfg.loadFile(configPath); err != nil {
			return nil, fmt.Errorf("config: %w", err)
		}
	}

	cfg.loadEnv()
	cfg.normalise()

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}

	return cfg, nil
}

// Default returns a Config populated with safe defaults (UNIX socket transport).
// SocketType and SocketAddress are left empty so normalise() can apply backward
// compat for old bind_address fields before falling through to UNIX defaults.
func Default() *Config {
	return &Config{
		SocketMode:   "0660",
		AuthToken:    "",
		AllowedPaths: []string{"/"},
		LogFormat:    "text",
		LogLevel:     "info",
	}
}

func (c *Config) loadFile(path string) error {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("reading %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, c); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	return nil
}

func (c *Config) loadEnv() {
	if v := os.Getenv("DAEMONBOX_SOCKET_TYPE"); v != "" {
		c.SocketType = v
	}
	if v := os.Getenv("DAEMONBOX_SOCKET_ADDRESS"); v != "" {
		c.SocketAddress = v
	}
	if v := os.Getenv("DAEMONBOX_SOCKET_MODE"); v != "" {
		c.SocketMode = v
	}
	// Backward compat: DAEMONBOX_BIND_ADDRESS sets TCP address when socket fields
	// haven't been explicitly configured via their dedicated env vars.
	if v := os.Getenv("DAEMONBOX_BIND_ADDRESS"); v != "" {
		if c.SocketType == "" && c.SocketAddress == "" {
			c.SocketType = "tcp"
			c.SocketAddress = v
		}
	}
	if v := os.Getenv("DAEMONBOX_AUTH_TOKEN"); v != "" {
		c.AuthToken = v
	}
	if v := os.Getenv("DAEMONBOX_ALLOWED_PATHS"); v != "" {
		c.AllowedPaths = strings.Split(v, ":")
	}
	if v := os.Getenv("DAEMONBOX_LOG_FORMAT"); v != "" {
		c.LogFormat = v
	}
	if v := os.Getenv("DAEMONBOX_LOG_LEVEL"); v != "" {
		c.LogLevel = v
	}
}

func (c *Config) normalise() {
	// Backward compat: migrate bind_address → socket fields when the new
	// socket fields were not explicitly configured.
	if c.BindAddress != "" && c.SocketType == "" && c.SocketAddress == "" {
		c.SocketType = "tcp"
		c.SocketAddress = c.BindAddress
	}
	// Apply defaults for socket fields if still unset.
	if c.SocketType == "" {
		c.SocketType = "unix"
	}
	if c.SocketAddress == "" {
		switch c.SocketType {
		case "unix":
			c.SocketAddress = "/var/run/daemonbox/agent.sock"
		default:
			c.SocketAddress = "127.0.0.1:8443"
		}
	}
	if c.SocketMode == "" {
		c.SocketMode = "0660"
	}
	// Validate socket type.
	switch c.SocketType {
	case "tcp", "unix":
	default:
		c.SocketType = "unix"
		c.SocketAddress = "127.0.0.1:8443"
	}
	if c.BindAddress == "" {
		c.BindAddress = c.SocketAddress
	}
	for i, p := range c.AllowedPaths {
		c.AllowedPaths[i] = filepath.Clean(p)
	}
	if c.LogFormat != "text" && c.LogFormat != "json" {
		c.LogFormat = "text"
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		c.LogLevel = "info"
	}
}

func (c *Config) validate() error {
	if c.AuthToken != "" && len(c.AuthToken) < 16 {
		return fmt.Errorf("auth_token must be at least 16 characters when set")
	}
	if c.SocketType == "unix" {
		if c.SocketAddress == "" {
			return fmt.Errorf("socket_address is required when socket_type is unix")
		}
		if c.SocketMode != "" {
			if _, err := strconv.ParseUint(c.SocketMode, 8, 32); err != nil {
				return fmt.Errorf("socket_mode must be an octal file mode (e.g. \"0660\"): %w", err)
			}
		}
	}
	return nil
}
