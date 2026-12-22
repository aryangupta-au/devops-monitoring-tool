package metrics

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
)

// cpuTimes holds the cumulative jiffy counters from the "cpu" line of
// /proc/stat. Utilisation is derived from the difference between two
// samples, never from a single reading.
type cpuTimes struct {
	user, nice, system, idle, iowait, irq, softirq, steal uint64
}

func (t cpuTimes) total() uint64 {
	return t.user + t.nice + t.system + t.idle + t.iowait + t.irq + t.softirq + t.steal
}

func (t cpuTimes) busy() uint64 { return t.total() - t.idle - t.iowait }

// usagePercent returns busy time between two samples as a percentage.
func usagePercent(prev, cur cpuTimes) float64 {
	totalDelta := cur.total() - prev.total()
	if totalDelta == 0 {
		return 0
	}
	busyDelta := cur.busy() - prev.busy()
	pct := float64(busyDelta) / float64(totalDelta) * 100
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// parseCPUStat extracts the aggregate "cpu" line from /proc/stat content.
func parseCPUStat(content string) (cpuTimes, error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 || fields[0] != "cpu" {
			continue
		}
		if len(fields) < 9 {
			return cpuTimes{}, fmt.Errorf("cpu line has %d fields, want at least 9", len(fields))
		}
		vals := make([]uint64, 8)
		for i := 0; i < 8; i++ {
			v, err := strconv.ParseUint(fields[i+1], 10, 64)
			if err != nil {
				return cpuTimes{}, fmt.Errorf("parse cpu field %d: %w", i, err)
			}
			vals[i] = v
		}
		return cpuTimes{
			user: vals[0], nice: vals[1], system: vals[2], idle: vals[3],
			iowait: vals[4], irq: vals[5], softirq: vals[6], steal: vals[7],
		}, nil
	}
	return cpuTimes{}, fmt.Errorf("no aggregate cpu line found")
}

// parseMemInfo extracts MemTotal and MemAvailable (converted to bytes)
// from /proc/meminfo content. MemAvailable is preferred over MemFree
// because it accounts for reclaimable page cache.
func parseMemInfo(content string) (totalBytes, availableBytes uint64, err error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		var target *uint64
		switch fields[0] {
		case "MemTotal:":
			target = &totalBytes
		case "MemAvailable:":
			target = &availableBytes
		default:
			continue
		}
		kb, convErr := strconv.ParseUint(fields[1], 10, 64)
		if convErr != nil {
			return 0, 0, fmt.Errorf("parse %s: %w", fields[0], convErr)
		}
		*target = kb * 1024
	}
	if totalBytes == 0 {
		return 0, 0, fmt.Errorf("MemTotal not found")
	}
	// Very old kernels lack MemAvailable; report what we have.
	return totalBytes, availableBytes, nil
}

// parseLoadAvg parses the first three fields of /proc/loadavg.
func parseLoadAvg(content string) (load1, load5, load15 float64, err error) {
	fields := strings.Fields(content)
	if len(fields) < 3 {
		return 0, 0, 0, fmt.Errorf("loadavg has %d fields, want at least 3", len(fields))
	}
	out := make([]float64, 3)
	for i := 0; i < 3; i++ {
		v, convErr := strconv.ParseFloat(fields[i], 64)
		if convErr != nil {
			return 0, 0, 0, fmt.Errorf("parse loadavg field %d: %w", i, convErr)
		}
		out[i] = v
	}
	return out[0], out[1], out[2], nil
}

// parseUptime parses the first field of /proc/uptime (seconds since boot).
func parseUptime(content string) (float64, error) {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return 0, fmt.Errorf("uptime content is empty")
	}
	return strconv.ParseFloat(fields[0], 64)
}
