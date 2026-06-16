// Package config handles daemonbox-agent configuration loading from files and environment variables.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config holds the full daemonbox-agent configuration.
type Config struct {
	// BindAddress is the IP:port the HTTP server listens on (default "127.0.0.1:8443").
	BindAddress string `json:"bind_address"`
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

// Default returns a Config populated with safe defaults.
func Default() *Config {
	return &Config{
		BindAddress:  "127.0.0.1:8443",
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
	if v := os.Getenv("DAEMONBOX_BIND_ADDRESS"); v != "" {
		c.BindAddress = v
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
	if c.BindAddress == "" {
		c.BindAddress = "127.0.0.1:8443"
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
	if c.AuthToken == "" {
		return fmt.Errorf("auth_token is required — set via config file or DAEMONBOX_AUTH_TOKEN environment variable")
	}
	if len(c.AuthToken) < 16 {
		return fmt.Errorf("auth_token must be at least 16 characters")
	}
	return nil
}
