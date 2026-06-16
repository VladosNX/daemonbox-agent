// Package systemd wraps systemctl and journalctl commands for service management.
package systemd

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const systemctl = "/usr/bin/systemctl"
const journalctl = "/usr/bin/journalctl"

// ServiceStatus represents the parsed state of a systemd service.
type ServiceStatus struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	LoadState     string `json:"load_state"`
	ActiveState   string `json:"active_state"`
	SubState      string `json:"sub_state"`
	Unit          string `json:"unit"`
	UnitFileState string `json:"unit_file_state,omitempty"` // enabled / disabled / static / masked / alias / indirect / generated
}

// ServiceDetail holds verbose information about a single service.
type ServiceDetail struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	LoadState     string `json:"load_state"`
	ActiveState   string `json:"active_state"`
	SubState      string `json:"sub_state"`
	Unit          string `json:"unit"`
	PID           string `json:"pid,omitempty"`
	MainPID       string `json:"main_pid,omitempty"`
	MemoryCurrent string `json:"memory_current,omitempty"`
	Uptime        string `json:"uptime,omitempty"`
}

// Manager provides methods for systemd service operations.
type Manager struct {
	systemctlPath  string
	journalctlPath string
}

// NewManager creates a new Manager with the systemctl binary paths.
func NewManager() (*Manager, error) {
	mgr := &Manager{
		systemctlPath:  systemctl,
		journalctlPath: journalctl,
	}
	return mgr, nil
}

// ListServices returns every available systemd service on disk, optionally
// filtered by a glob pattern. Each entry carries both the unit-file enablement
// state (enabled/disabled/static/masked) and the runtime load/active/sub state.
func (m *Manager) ListServices(ctx context.Context, pattern string) ([]ServiceStatus, error) {
	// Phase 1: list-unit-files — every service on disk regardless of load state.
	ufOut, err := m.runCmd(ctx, m.systemctlPath,
		"list-unit-files", "--type=service", "--no-legend", "--no-pager",
	)
	if err != nil {
		return nil, fmt.Errorf("list unit files: %w", err)
	}
	all := parseUnitFiles(string(ufOut))

	// Phase 2: systemctl show on every discovered unit to get runtime states.
	// This loads never-loaded units (e.g. ollama) on demand, unlike list-units --all
	// which only shows units already known to systemd. Template units (containing @)
	// are excluded because systemctl show rejects them.
	unitNames := make([]string, 0, len(all))
	for _, s := range all {
		if !strings.Contains(s.Unit, "@") {
			unitNames = append(unitNames, s.Unit)
		}
	}
	if len(unitNames) > 0 {
		showOut, err := m.runCmd(ctx, m.systemctlPath,
			append([]string{"show", "--no-pager",
				"--property=Id,Description,LoadState,ActiveState,SubState"}, unitNames...)...,
		)
		if err == nil {
			overlayShowStates(all, parseShowMultiOutput(string(showOut)))
		}
	}

	// Optional glob filter.
	if pattern != "" {
		filtered := make([]ServiceStatus, 0, len(all))
		for _, s := range all {
			if matched, _ := filepath.Match(pattern, s.Name); matched {
				filtered = append(filtered, s)
			} else if matched, _ := filepath.Match(pattern, s.Unit); matched {
				filtered = append(filtered, s)
			}
		}
		all = filtered
	}

	return all, nil
}

// StartService starts a service by name.
func (m *Manager) StartService(ctx context.Context, name string) error {
	out, err := m.runCmd(ctx, m.systemctlPath, "start", name)
	if err != nil {
		return fmt.Errorf("start %s: %w — %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// StopService stops a service by name.
func (m *Manager) StopService(ctx context.Context, name string) error {
	out, err := m.runCmd(ctx, m.systemctlPath, "stop", name)
	if err != nil {
		return fmt.Errorf("stop %s: %w — %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RestartService restarts a service by name.
func (m *Manager) RestartService(ctx context.Context, name string) error {
	out, err := m.runCmd(ctx, m.systemctlPath, "restart", name)
	if err != nil {
		return fmt.Errorf("restart %s: %w — %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// EnableService enables a service (starts at boot).
func (m *Manager) EnableService(ctx context.Context, name string) error {
	out, err := m.runCmd(ctx, m.systemctlPath, "enable", name)
	if err != nil {
		return fmt.Errorf("enable %s: %w — %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// DisableService disables a service (does not start at boot).
func (m *Manager) DisableService(ctx context.Context, name string) error {
	out, err := m.runCmd(ctx, m.systemctlPath, "disable", name)
	if err != nil {
		return fmt.Errorf("disable %s: %w — %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// GetServiceStatus fetches detailed status for a single service using `systemctl show`.
func (m *Manager) GetServiceStatus(ctx context.Context, name string) (*ServiceDetail, error) {
	out, err := m.runCmd(ctx, m.systemctlPath, "show", name, "--type=service", "--no-pager")
	if err != nil {
		return nil, fmt.Errorf("show %s: %w", name, err)
	}
	return parseShowOutput(name, string(out))
}

// GetServiceLogs fetches recent journald logs for a service.
// lines controls the number of log lines (0 defaults to 50).
func (m *Manager) GetServiceLogs(ctx context.Context, name string, lines int) (string, error) {
	if lines <= 0 {
		lines = 50
	}
	out, err := m.runCmd(ctx, m.journalctlPath,
		"-u", name,
		"--no-pager",
		"--output=short",
		fmt.Sprintf("--lines=%d", lines),
	)
	if err != nil {
		return "", fmt.Errorf("journalctl %s: %w", name, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// parseUnitFiles parses the columnar output of `systemctl list-unit-files --no-legend`.
// Columns: UNIT FILE, STATE (enabled / disabled / static / masked / indirect / generated).
func parseUnitFiles(output string) []ServiceStatus {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	services := make([]ServiceStatus, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		services = append(services, ServiceStatus{
			Name:          stripSuffix(fields[0], ".service"),
			Unit:          fields[0],
			UnitFileState: fields[1],
			Description:   fields[0],
		})
	}
	return services
}

// parseShowMultiOutput parses the multi-stanza output of `systemctl show unit1 unit2 ...`.
// Each stanza is key=value lines separated by a blank line. Boundaries are detected at
// Id= (the first property we requested), which also carries the unit name.
func parseShowMultiOutput(output string) []ServiceStatus {
	stanzas := strings.Split(strings.TrimSpace(output), "\n\n")
	services := make([]ServiceStatus, 0, len(stanzas))
	for _, stanza := range stanzas {
		stanza = strings.TrimSpace(stanza)
		if stanza == "" {
			continue
		}
		var s ServiceStatus
		for _, line := range strings.Split(stanza, "\n") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				continue
			}
			switch parts[0] {
			case "Id":
				s.Unit = parts[1]
				s.Name = stripSuffix(parts[1], ".service")
			case "Description":
				s.Description = parts[1]
			case "LoadState":
				s.LoadState = parts[1]
			case "ActiveState":
				s.ActiveState = parts[1]
			case "SubState":
				s.SubState = parts[1]
			}
		}
		if s.Name != "" {
			services = append(services, s)
		}
	}
	return services
}

// overlayShowStates applies the runtime states from src (from systemctl show) onto
// the corresponding entries in dst (from list-unit-files), matching by Unit.
func overlayShowStates(dst []ServiceStatus, src []ServiceStatus) {
	byUnit := make(map[string]int, len(dst))
	for i, d := range dst {
		byUnit[d.Unit] = i
	}
	for _, s := range src {
		if idx, ok := byUnit[s.Unit]; ok {
			dst[idx].LoadState = s.LoadState
			dst[idx].ActiveState = s.ActiveState
			dst[idx].SubState = s.SubState
			if s.Description != "" {
				dst[idx].Description = s.Description
			}
		}
	}
}

// stripSuffix removes suffix s from v when v ends with s.
func stripSuffix(v, s string) string {
	if strings.HasSuffix(v, s) {
		return v[:len(v)-len(s)]
	}
	return v
}

// parseShowOutput parses `systemctl show` key=value output into a ServiceDetail.
func parseShowOutput(name, output string) (*ServiceDetail, error) {
	d := &ServiceDetail{Name: name}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key, value := parts[0], parts[1]
		switch key {
		case "Id":
			d.Unit = value
		case "Description":
			d.Description = value
		case "LoadState":
			d.LoadState = value
		case "ActiveState":
			d.ActiveState = value
		case "SubState":
			d.SubState = value
		case "PIDFile":
			d.PID = value
		case "MainPID":
			// Omit zero-value PIDs.
			if value != "0" {
				d.MainPID = value
			}
		case "MemoryCurrent":
			// systemd returns [not set] when the service has never reported memory.
			if value != "[not set]" {
				d.MemoryCurrent = value
			}
		case "ActiveEnterTimestamp":
			d.Uptime = value
		}
	}
	return d, nil
}

func (m *Manager) runCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// MarshalJSON implements json.Marshaler for ServiceDetail.
func (s ServiceDetail) MarshalJSON() ([]byte, error) {
	type Alias ServiceDetail
	return json.Marshal(&struct {
		*Alias
	}{
		Alias: (*Alias)(&s),
	})
}
