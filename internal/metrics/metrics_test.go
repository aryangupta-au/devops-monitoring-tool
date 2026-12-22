package metrics

import (
	"os"
	"path/filepath"
	"testing"
)

const sampleStat = `cpu  1000 20 500 8000 100 0 50 10 0 0
cpu0 500 10 250 4000 50 0 25 5 0 0
intr 12345
`

func TestParseCPUStat(t *testing.T) {
	times, err := parseCPUStat(sampleStat)
	if err != nil {
		t.Fatalf("parseCPUStat: %v", err)
	}
	if times.user != 1000 || times.idle != 8000 || times.steal != 10 {
		t.Fatalf("unexpected times: %+v", times)
	}
	if _, err := parseCPUStat("intr 1\n"); err == nil {
		t.Fatal("expected error when cpu line is missing")
	}
}

func TestUsagePercent(t *testing.T) {
	prev := cpuTimes{user: 100, system: 100, idle: 800} // total 1000, busy 200
	cur := cpuTimes{user: 200, system: 200, idle: 1600} // total 2000, busy 400
	if got := usagePercent(prev, cur); got != 20 {
		t.Fatalf("usagePercent = %v, want 20", got)
	}
	if got := usagePercent(cur, cur); got != 0 {
		t.Fatalf("identical samples should give 0, got %v", got)
	}
}

func TestParseMemInfo(t *testing.T) {
	content := "MemTotal:       16384000 kB\nMemFree:         1024000 kB\nMemAvailable:    8192000 kB\n"
	total, available, err := parseMemInfo(content)
	if err != nil {
		t.Fatalf("parseMemInfo: %v", err)
	}
	if total != 16384000*1024 || available != 8192000*1024 {
		t.Fatalf("total=%d available=%d", total, available)
	}
	if _, _, err := parseMemInfo("MemFree: 1 kB\n"); err == nil {
		t.Fatal("expected error without MemTotal")
	}
}

func TestParseLoadAvgAndUptime(t *testing.T) {
	load1, load5, load15, err := parseLoadAvg("0.52 0.58 0.59 1/234 5678\n")
	if err != nil || load1 != 0.52 || load5 != 0.58 || load15 != 0.59 {
		t.Fatalf("parseLoadAvg = %v %v %v, err %v", load1, load5, load15, err)
	}
	uptime, err := parseUptime("123456.78 98765.43\n")
	if err != nil || uptime != 123456.78 {
		t.Fatalf("parseUptime = %v, err %v", uptime, err)
	}
	if _, err := parseUptime(""); err == nil {
		t.Fatal("expected error for empty uptime")
	}
}

// TestCollectorWithFakeProc builds a temporary /proc layout so the
// collector logic is tested identically on every platform.
func TestCollectorWithFakeProc(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"stat":    sampleStat,
		"meminfo": "MemTotal: 16384000 kB\nMemAvailable: 8192000 kB\n",
		"loadavg": "1.00 0.50 0.25 2/100 999\n",
		"uptime":  "3600.50 7000.00\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Two fake process directories plus a non-numeric entry.
	for _, name := range []string{"101", "202", "self"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	collector := &Collector{diskPath: dir, procDir: dir}
	snap := collector.Collect()
	if snap.CPU.Percent != 0 {
		t.Errorf("first CPU sample should be 0, got %v", snap.CPU.Percent)
	}
	if snap.CPU.Load1 != 1.00 || snap.UptimeSeconds != 3600.50 {
		t.Errorf("load/uptime wrong: %+v uptime %v", snap.CPU, snap.UptimeSeconds)
	}
	if snap.Memory.Percent != 50 {
		t.Errorf("memory percent = %v, want 50", snap.Memory.Percent)
	}
	if snap.Processes != 2 {
		t.Errorf("processes = %d, want 2", snap.Processes)
	}
	if snap.CPU.Cores < 1 || snap.GoVersion == "" || snap.Hostname == "" {
		t.Errorf("runtime fields missing: %+v", snap)
	}
}

// TestCollectorMissingProc ensures a host without /proc still yields
// a snapshot with runtime fields instead of an error or panic.
func TestCollectorMissingProc(t *testing.T) {
	collector := &Collector{diskPath: t.TempDir(), procDir: filepath.Join(t.TempDir(), "absent")}
	snap := collector.Collect()
	if snap.Memory.TotalBytes != 0 || snap.UptimeSeconds != 0 || snap.Processes != 0 {
		t.Errorf("expected zero /proc fields, got %+v", snap)
	}
	if snap.CPU.Cores < 1 {
		t.Error("core count should still be reported")
	}
}
