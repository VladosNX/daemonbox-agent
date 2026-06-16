package power

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Manager handles system power operations: reboot, shutdown, and uptime queries.
type Manager struct {
	shutdownBin string
	rebootBin   string
}

// NewManager creates a new power Manager.
func NewManager() *Manager {
	return &Manager{
		shutdownBin: "/usr/sbin/shutdown",
		rebootBin:   "/usr/sbin/reboot",
	}
}

// Reboot schedules an immediate system reboot.
func (m *Manager) Reboot(ctx context.Context) error {
	out, err := m.runCmd(ctx, m.rebootBin)
	if err != nil {
		return fmt.Errorf("reboot failed: %w — %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Shutdown schedules an immediate system shutdown and power-off.
func (m *Manager) Shutdown(ctx context.Context) error {
	out, err := m.runCmd(ctx, m.shutdownBin, "-h", "now")
	if err != nil {
		return fmt.Errorf("shutdown failed: %w — %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ShutdownCancel cancels a pending shutdown.
func (m *Manager) ShutdownCancel(ctx context.Context) error {
	out, err := m.runCmd(ctx, m.shutdownBin, "-c")
	if err != nil {
		return fmt.Errorf("shutdown cancel failed: %w — %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// UptimeInfo holds uptime and boot time information.
type UptimeInfo struct {
	UptimeSeconds float64 `json:"uptime_seconds"`
	UptimeHuman   string  `json:"uptime_human"`
	CurrentTime   string  `json:"current_time"`
	BootTime      string  `json:"boot_time"`
}

// GetUptime returns system uptime information.
func (m *Manager) GetUptime(ctx context.Context) (*UptimeInfo, error) {
	// Read /proc/uptime.
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return nil, fmt.Errorf("reading /proc/uptime: %w", err)
	}

	fields := strings.Fields(string(data))
	if len(fields) < 1 {
		return nil, fmt.Errorf("unexpected /proc/uptime format")
	}

	uptimeSecs := 0.0
	if _, err := fmt.Sscanf(fields[0], "%f", &uptimeSecs); err != nil {
		return nil, fmt.Errorf("parsing uptime: %w", err)
	}

	now := time.Now()
	bootTime := now.Add(-time.Duration(uptimeSecs) * time.Second)

	return &UptimeInfo{
		UptimeSeconds: uptimeSecs,
		UptimeHuman:   formatDuration(uptimeSecs),
		CurrentTime:   now.Format(time.RFC3339),
		BootTime:      bootTime.Format(time.RFC3339),
	}, nil
}

func (m *Manager) runCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// formatDuration converts seconds into a human-readable duration string.
func formatDuration(secs float64) string {
	d := time.Duration(secs) * time.Second
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	secsInt := int(d.Seconds()) % 60

	parts := make([]string, 0, 4)
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 || days > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	parts = append(parts, fmt.Sprintf("%dm", mins), fmt.Sprintf("%ds", secsInt))
	return strings.Join(parts, " ")
}
