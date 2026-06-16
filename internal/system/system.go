package system

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Info holds comprehensive system information.
type Info struct {
	Hostname    string   `json:"hostname"`
	OS          string   `json:"os"`
	Kernel      string   `json:"kernel"`
	Arch        string   `json:"arch"`
	CPUCores    int      `json:"cpu_cores"`
	CPUUsage    float64  `json:"cpu_usage_percent"`
	Memory      *Memory  `json:"memory"`
	Disk        *Disk    `json:"disk"`
	Temperature *Temp    `json:"temperature,omitempty"`
	LoadAvg     *LoadAvg `json:"load_average"`
}

// Memory holds RAM usage information (in bytes).
type Memory struct {
	Total     uint64  `json:"total_bytes"`
	Used      uint64  `json:"used_bytes"`
	Free      uint64  `json:"free_bytes"`
	Available uint64  `json:"available_bytes"`
	Percent   float64 `json:"used_percent"`
}

// Disk holds filesystem usage information for a given path.
type Disk struct {
	Path        string  `json:"path"`
	Total       uint64  `json:"total_bytes"`
	Used        uint64  `json:"used_bytes"`
	Free        uint64  `json:"free_bytes"`
	Percent     float64 `json:"used_percent"`
	FSType      string  `json:"fs_type,omitempty"`
}

// Temp holds temperature readings.
type Temp struct {
	Sensor    string  `json:"sensor"`
	TempC     float64 `json:"temp_celsius"`
	TempF     float64 `json:"temp_fahrenheit"`
}

// LoadAvg holds system load averages.
type LoadAvg struct {
	One     float64 `json:"1m"`
	Five    float64 `json:"5m"`
	Fifteen float64 `json:"15m"`
}

// Collector gathers system metrics.
type Collector struct{}

// NewCollector creates a new Collector.
func NewCollector() *Collector {
	return &Collector{}
}

// Collect gathers all system information in a single call.
func (c *Collector) Collect(ctx context.Context) (*Info, error) {
	hostname, _ := os.Hostname()
	info := &Info{
		Hostname: hostname,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		CPUCores: runtime.NumCPU(),
	}

	// Kernel version.
	if kernel, err := readFirstLine("/proc/sys/kernel/ostype"); err == nil {
		info.OS = kernel
	}
	if release, err := readFirstLine("/proc/sys/kernel/osrelease"); err == nil {
		info.Kernel = release
	}

	// CPU usage.
	if cpu, err := getCPUPercent(ctx); err == nil {
		info.CPUUsage = math.Round(cpu*100) / 100
	}

	// Memory.
	if mem, err := getMemory(); err == nil {
		info.Memory = mem
	}

	// Disk.
	if disk, err := getDisk("/"); err == nil {
		info.Disk = disk
	}

	// Temperature.
	if temp, err := getTemperature(); err == nil {
		info.Temperature = temp
	}

	// Load average.
	if load, err := getLoadAvg(); err == nil {
		info.LoadAvg = load
	}

	return info, nil
}

// getCPUPercent measures CPU usage over a short interval.
func getCPUPercent(ctx context.Context) (float64, error) {
	prevIdle, prevTotal, err := readCPUTimes()
	if err != nil {
		return 0, err
	}

	// Sleep for a short interval.
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-time.After(500 * time.Millisecond):
	}

	idle, total, err := readCPUTimes()
	if err != nil {
		return 0, err
	}

	deltaIdle := idle - prevIdle
	deltaTotal := total - prevTotal

	if deltaTotal == 0 {
		return 0, nil
	}

	return (1.0 - float64(deltaIdle)/float64(deltaTotal)) * 100.0, nil
}

// readCPUTimes parses the first line of /proc/stat to get aggregate CPU times.
func readCPUTimes() (idle, total uint64, err error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, err
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	if !scanner.Scan() {
		return 0, 0, fmt.Errorf("empty /proc/stat")
	}
	line := scanner.Text()
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, fmt.Errorf("unexpected /proc/stat format")
	}

	var values [8]uint64
	for i := 1; i < len(fields) && i <= 8; i++ {
		v, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("parsing cpu field: %w", err)
		}
		values[i-1] = v
	}

	// Idle is field 4 (idle).
	idle = values[3]
	// Total is sum of user, nice, system, idle, iowait, irq, softirq, steal.
	total = values[0] + values[1] + values[2] + values[3] + values[4] + values[5] + values[6] + values[7]

	return idle, total, nil
}

// getMemory parses /proc/meminfo for memory statistics.
func getMemory() (*Memory, error) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil, err
	}
	defer file.Close()

	mem := &Memory{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			mem.Total = parseKbValue(line)
		case strings.HasPrefix(line, "MemFree:"):
			mem.Free = parseKbValue(line)
		case strings.HasPrefix(line, "MemAvailable:"):
			mem.Available = parseKbValue(line)
		}
	}

	mem.Used = mem.Total - mem.Available
	if mem.Total > 0 {
		mem.Percent = math.Round(float64(mem.Used)/float64(mem.Total)*1000) / 10
	}

	return mem, scanner.Err()
}

// getDisk parses `df` output for disk usage at a given mount path.
func getDisk(path string) (*Disk, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "df", "-B1", "--output=size,used,avail,fstype", path).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("df failed: %w", err)
	}

	disk := &Disk{Path: path}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return nil, fmt.Errorf("unexpected df output")
	}

	// Skip header line, parse first data line.
	fields := strings.Fields(lines[1])
	if len(fields) >= 3 {
		disk.Total, _ = strconv.ParseUint(fields[0], 10, 64)
		disk.Used, _ = strconv.ParseUint(fields[1], 10, 64)
		disk.Free, _ = strconv.ParseUint(fields[2], 10, 64)
	}
	if len(fields) >= 4 {
		disk.FSType = fields[3]
	}
	if disk.Total > 0 {
		disk.Percent = math.Round(float64(disk.Used)/float64(disk.Total)*1000) / 10
	}

	return disk, nil
}

// getTemperature reads the first available temperature sensor from /sys/class/thermal.
func getTemperature() (*Temp, error) {
	entries, err := os.ReadDir("/sys/class/thermal")
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "thermal_zone") {
			continue
		}
		typePath := fmt.Sprintf("/sys/class/thermal/%s/type", e.Name())
		tempPath := fmt.Sprintf("/sys/class/thermal/%s/temp", e.Name())

		sensorType, err := readFirstLine(typePath)
		if err != nil {
			continue
		}
		tempRaw, err := readFirstLine(tempPath)
		if err != nil {
			continue
		}

		tempMilli, err := strconv.ParseInt(strings.TrimSpace(tempRaw), 10, 64)
		if err != nil {
			continue
		}

		tempC := float64(tempMilli) / 1000.0
		tempF := tempC*9.0/5.0 + 32.0

		return &Temp{
			Sensor: sensorType,
			TempC:  math.Round(tempC*10) / 10,
			TempF:  math.Round(tempF*10) / 10,
		}, nil
	}

	return nil, fmt.Errorf("no temperature sensors found")
}

// getLoadAvg reads /proc/loadavg for load averages.
func getLoadAvg() (*LoadAvg, error) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return nil, fmt.Errorf("unexpected /proc/loadavg format")
	}

	load := &LoadAvg{}
	load.One, _ = strconv.ParseFloat(fields[0], 64)
	load.Five, _ = strconv.ParseFloat(fields[1], 64)
	load.Fifteen, _ = strconv.ParseFloat(fields[2], 64)

	return load, nil
}

// readFirstLine reads the first non-empty line from a file.
func readFirstLine(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	if scanner.Scan() {
		return strings.TrimSpace(scanner.Text()), nil
	}
	return "", fmt.Errorf("empty file: %s", path)
}

// parseKbValue parses a "/proc/meminfo" style "value kB" line.
func parseKbValue(line string) uint64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	// Value is the second field, in kB. Convert to bytes.
	v, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	// /proc/meminfo values are in kilobytes.
	return v * 1024
}

// GetLoadAvg is an exported wrapper for getLoadAvg.
func GetLoadAvg() (*LoadAvg, error) {
	return getLoadAvg()
}

// GetTemperature is an exported wrapper for getTemperature.
func GetTemperature() (*Temp, error) {
	return getTemperature()
}
