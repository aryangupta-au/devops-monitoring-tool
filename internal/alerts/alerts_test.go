package alerts

import (
	"testing"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/config"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/health"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/metrics"
)

func testEngine(now *time.Time) *Engine {
	engine := NewEngine(config.AlertRules{
		CPUPercent:          90,
		MemoryPercent:       90,
		DiskPercent:         85,
		ConsecutiveFailures: 3,
		CooldownSeconds:     300,
	})
	engine.Now = func() time.Time { return *now }
	return engine
}

func snapshot(cpu, memory, disk float64) metrics.Snapshot {
	return metrics.Snapshot{
		CPU:    metrics.CPU{Percent: cpu},
		Memory: metrics.Memory{Percent: memory},
		Disk:   metrics.Disk{Percent: disk},
	}
}

func TestThresholdAlertAndCooldown(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	engine := testEngine(&now)

	fired := engine.Evaluate(snapshot(95, 10, 10), nil)
	if len(fired) != 1 || fired[0].Rule != "cpu_threshold" || fired[0].Severity != SeverityCritical {
		t.Fatalf("expected one critical CPU alert, got %+v", fired)
	}
	// Still over threshold a minute later: cooldown suppresses it.
	now = now.Add(time.Minute)
	if fired := engine.Evaluate(snapshot(96, 10, 10), nil); len(fired) != 0 {
		t.Fatalf("cooldown should suppress repeat alert, got %+v", fired)
	}
	// After the cooldown expires it may fire again.
	now = now.Add(5 * time.Minute)
	if fired := engine.Evaluate(snapshot(96, 10, 10), nil); len(fired) != 1 {
		t.Fatalf("expected alert after cooldown, got %+v", fired)
	}
}

func TestBelowThresholdStaysQuiet(t *testing.T) {
	now := time.Now()
	engine := testEngine(&now)
	if fired := engine.Evaluate(snapshot(89.9, 89.9, 84.9), nil); len(fired) != 0 {
		t.Fatalf("no alert expected below thresholds, got %+v", fired)
	}
}

func TestConsecutiveFailures(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	engine := testEngine(&now)
	down := []health.Result{{Name: "api", URL: "http://example.invalid", Healthy: false, Error: "connection refused"}}
	up := []health.Result{{Name: "api", URL: "http://example.invalid", Healthy: true, StatusCode: 200}}

	// Two failures: not yet an alert.
	for i := 0; i < 2; i++ {
		if fired := engine.Evaluate(snapshot(0, 0, 0), down); len(fired) != 0 {
			t.Fatalf("failure %d should not alert yet: %+v", i+1, fired)
		}
	}
	// Third consecutive failure fires.
	fired := engine.Evaluate(snapshot(0, 0, 0), down)
	if len(fired) != 1 || fired[0].Rule != "endpoint_down:api" {
		t.Fatalf("expected endpoint_down alert, got %+v", fired)
	}
	// A success resets the streak.
	engine.Evaluate(snapshot(0, 0, 0), up)
	if streak := engine.FailStreak("api"); streak != 0 {
		t.Fatalf("streak should reset after success, got %d", streak)
	}
	// And the next single failure does not alert.
	now = now.Add(time.Hour) // move past cooldown to isolate streak logic
	if fired := engine.Evaluate(snapshot(0, 0, 0), down); len(fired) != 0 {
		t.Fatalf("single failure after recovery should not alert: %+v", fired)
	}
}

func TestDisabledThreshold(t *testing.T) {
	engine := NewEngine(config.AlertRules{ConsecutiveFailures: 1, CooldownSeconds: 60})
	if fired := engine.Evaluate(snapshot(100, 100, 100), nil); len(fired) != 0 {
		t.Fatalf("zero thresholds disable rules, got %+v", fired)
	}
}
