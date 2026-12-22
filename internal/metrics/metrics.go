// Package metrics collects host system metrics.
//
// On Linux the collector reads /proc (stat, meminfo, loadavg, uptime)
// and uses statfs for disk usage. On other platforms the /proc-backed
// fields fall back to zero values while the Go runtime fields (CPU
// count, goroutines, Go version) are still reported, so the program
// builds and runs everywhere and degrades gracefully.
package metrics

import "time"

// CPU describes processor utilisation at collection time.
type CPU struct {
	// Percent is utilisation since the previous collection (0-100).
	// The first collection after start-up reports 0 because there is
	// no earlier sample to diff against.
	Percent float64 `json:"percent"`
	Cores   int     `json:"cores"`
	Load1   float64 `json:"load1"`
	Load5   float64 `json:"load5"`
	Load15  float64 `json:"load15"`
}

// Memory describes physical RAM usage, in bytes.
type Memory struct {
	TotalBytes     uint64  `json:"total_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	Percent        float64 `json:"percent"`
}

// Disk describes filesystem usage for one mount path, in bytes.
type Disk struct {
	Path       string  `json:"path"`
	TotalBytes uint64  `json:"total_bytes"`
	FreeBytes  uint64  `json:"free_bytes"`
	UsedBytes  uint64  `json:"used_bytes"`
	Percent    float64 `json:"percent"`
}

// Snapshot is one complete set of host metrics.
type Snapshot struct {
	Timestamp     time.Time `json:"timestamp"`
	Hostname      string    `json:"hostname"`
	OS            string    `json:"os"`
	Arch          string    `json:"arch"`
	GoVersion     string    `json:"go_version"`
	Goroutines    int       `json:"goroutines"`
	UptimeSeconds float64   `json:"uptime_seconds"`
	Processes     int       `json:"processes"`
	CPU           CPU       `json:"cpu"`
	Memory        Memory    `json:"memory"`
	Disk          Disk      `json:"disk"`
}

// percent returns used/total as a percentage, guarding against a
// zero total (which happens when a data source is unavailable).
func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) / float64(total) * 100
}
