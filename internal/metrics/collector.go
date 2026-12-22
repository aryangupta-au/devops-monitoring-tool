package metrics

import (
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"
)

// Collector gathers snapshots. It is safe for concurrent use; the
// mutex protects the previous CPU sample used for the utilisation
// delta.
type Collector struct {
	diskPath string
	procDir  string // overridable in tests

	mu      sync.Mutex
	prevCPU cpuTimes
	hasPrev bool
}

// NewCollector returns a collector that reports disk usage for diskPath
// ("/" when empty).
func NewCollector(diskPath string) *Collector {
	if diskPath == "" {
		diskPath = "/"
	}
	return &Collector{diskPath: diskPath, procDir: "/proc"}
}

// Collect reads every available data source and returns a snapshot.
// Individual source failures (for example /proc missing on macOS)
// leave the corresponding fields at zero instead of failing the
// whole collection — a partial snapshot is more useful than none.
func (c *Collector) Collect() Snapshot {
	hostname, _ := os.Hostname()
	snap := Snapshot{
		Timestamp:  time.Now().UTC(),
		Hostname:   hostname,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		GoVersion:  runtime.Version(),
		Goroutines: runtime.NumGoroutine(),
	}
	snap.CPU.Cores = runtime.NumCPU()
	snap.CPU.Percent = c.cpuPercent()
	if load1, load5, load15, err := c.readLoadAvg(); err == nil {
		snap.CPU.Load1, snap.CPU.Load5, snap.CPU.Load15 = load1, load5, load15
	}
	if total, available, err := c.readMemory(); err == nil {
		used := uint64(0)
		if total > available {
			used = total - available
		}
		snap.Memory = Memory{
			TotalBytes:     total,
			AvailableBytes: available,
			UsedBytes:      used,
			Percent:        percent(used, total),
		}
	}
	if disk, err := diskUsage(c.diskPath); err == nil {
		snap.Disk = disk
	} else {
		snap.Disk = Disk{Path: c.diskPath}
	}
	if uptime, err := c.readUptime(); err == nil {
		snap.UptimeSeconds = uptime
	}
	snap.Processes = c.countProcesses()
	return snap
}

func (c *Collector) cpuPercent() float64 {
	data, err := os.ReadFile(c.procDir + "/stat")
	if err != nil {
		return 0
	}
	cur, err := parseCPUStat(string(data))
	if err != nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasPrev {
		c.prevCPU, c.hasPrev = cur, true
		return 0
	}
	pct := usagePercent(c.prevCPU, cur)
	c.prevCPU = cur
	return pct
}

func (c *Collector) readMemory() (total, available uint64, err error) {
	data, err := os.ReadFile(c.procDir + "/meminfo")
	if err != nil {
		return 0, 0, err
	}
	return parseMemInfo(string(data))
}

func (c *Collector) readLoadAvg() (float64, float64, float64, error) {
	data, err := os.ReadFile(c.procDir + "/loadavg")
	if err != nil {
		return 0, 0, 0, err
	}
	return parseLoadAvg(string(data))
}

func (c *Collector) readUptime() (float64, error) {
	data, err := os.ReadFile(c.procDir + "/uptime")
	if err != nil {
		return 0, err
	}
	return parseUptime(string(data))
}

// countProcesses counts numeric entries in /proc (one per process).
// Returns 0 where /proc does not exist.
func (c *Collector) countProcesses() int {
	entries, err := os.ReadDir(c.procDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err == nil {
			count++
		}
	}
	return count
}
