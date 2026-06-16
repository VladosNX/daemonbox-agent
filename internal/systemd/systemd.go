// Package systemd wraps systemctl and journalctl commands for service management.
package systemd

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const systemctl = "/usr/bin/systemctl"
const journalctl = "/usr/bin/journalctl"

// ServiceStatus represents the parsed state of a systemd service.
type ServiceStatus struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	LoadState   string `json:"load_state"`
	ActiveState string `json:"active_state"`
	SubState    string `json:"sub_state"`
	Unit        string `json:"unit"`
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

// ListServices returns all loaded systemd units, optionally filtered by a glob pattern.
func (m *Manager) ListServices(ctx context.Context, pattern string) ([]ServiceStatus, error) {
	args := []string{"list-units", "--type=service", "--all", "--no-legend", "--no-pager"}
	if pattern != "" {
		args = append(args, pattern)
	}
	out, err := m.runCmd(ctx, m.systemctlPath, args...)
	if err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}
	return parseListUnits(string(out))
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

// parseListUnits parses the columnar output of `systemctl list-units --no-legend`.
func parseListUnits(output string) ([]ServiceStatus, error) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	services := make([]ServiceStatus, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Columns: UNIT LOAD ACTIVE SUB DESCRIPTION
		fields := splitFields(line, 5)
		if len(fields) < 4 {
			continue
		}
		desc := ""
		if len(fields) >= 5 {
			desc = fields[4]
		}
		services = append(services, ServiceStatus{
			Name:        fields[0],
			Description: desc,
			LoadState:   fields[1],
			ActiveState: fields[2],
			SubState:    fields[3],
			Unit:        fields[0],
		})
	}
	return services, nil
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
			d.MainPID = value
		case "MemoryCurrent":
			d.MemoryCurrent = value
		case "ActiveEnterTimestamp":
			d.Uptime = value
		}
	}
	return d, nil
}

// splitFields splits a line into at most n fields, preserving the last field
// as the remainder (so descriptions with spaces are kept whole).
func splitFields(line string, n int) []string {
	fields := strings.Fields(line)
	if len(fields) <= n {
		return fields
	}
	// Merge excess fields into the last slot (description).
	last := strings.Join(fields[n-1:], " ")
	result := make([]string, n)
	copy(result, fields[:n-1])
	result[n-1] = last
	return result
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
