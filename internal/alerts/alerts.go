// Package alerts evaluates monitoring data against alerting rules.
//
// Three rule types are supported:
//   - threshold rules: CPU, memory or disk utilisation at or above a
//     configured percentage;
//   - consecutive-failure rules: an endpoint that has failed its
//     health check N times in a row (a single blip does not page
//     anyone);
//   - cooldown: after a rule fires it stays quiet for the configured
//     period, so a sustained problem produces one alert, not one per
//     collection cycle.
package alerts

import (
	"fmt"
	"sync"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/config"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/health"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/metrics"
)

// Severity ranks how urgent an alert is.
type Severity string

const (
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// Alert is one fired rule.
type Alert struct {
	Rule     string    `json:"rule"` // e.g. "cpu_threshold", "endpoint_down:api"
	Severity Severity  `json:"severity"`
	Message  string    `json:"message"`
	Value    float64   `json:"value,omitempty"`
	FiredAt  time.Time `json:"fired_at"`
}

// Engine holds the state needed between evaluations (failure streaks
// and cooldown timestamps). Safe for concurrent use.
type Engine struct {
	rules config.AlertRules
	Now   func() time.Time // overridable in tests

	mu         sync.Mutex
	failStreak map[string]int
	lastFired  map[string]time.Time
}

// NewEngine returns an engine using the given rules.
func NewEngine(rules config.AlertRules) *Engine {
	return &Engine{
		rules:      rules,
		failStreak: make(map[string]int),
		lastFired:  make(map[string]time.Time),
	}
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().UTC()
}

// Evaluate checks one snapshot plus the latest health results and
// returns the alerts that fire now (possibly none). Rules still in
// cooldown are suppressed.
func (e *Engine) Evaluate(snap metrics.Snapshot, results []health.Result) []Alert {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	var fired []Alert

	thresholds := []struct {
		rule, label string
		value, max  float64
	}{
		{"cpu_threshold", "CPU", snap.CPU.Percent, e.rules.CPUPercent},
		{"memory_threshold", "Memory", snap.Memory.Percent, e.rules.MemoryPercent},
		{"disk_threshold", "Disk", snap.Disk.Percent, e.rules.DiskPercent},
	}
	for _, t := range thresholds {
		if t.max <= 0 || t.value < t.max {
			continue
		}
		severity := SeverityWarning
		if t.value >= 95 {
			severity = SeverityCritical
		}
		alert := Alert{
			Rule:     t.rule,
			Severity: severity,
			Message:  fmt.Sprintf("%s utilisation %.1f%% is at or above the %.1f%% threshold", t.label, t.value, t.max),
			Value:    t.value,
			FiredAt:  now,
		}
		if e.tryFire(alert, now) {
			fired = append(fired, alert)
		}
	}

	required := e.rules.FailuresRequired()
	for _, r := range results {
		if r.Healthy {
			e.failStreak[r.Name] = 0
			continue
		}
		e.failStreak[r.Name]++
		if e.failStreak[r.Name] < required {
			continue
		}
		alert := Alert{
			Rule:     "endpoint_down:" + r.Name,
			Severity: SeverityCritical,
			Message: fmt.Sprintf("Endpoint %s (%s) failed %d consecutive health checks; last error: %s",
				r.Name, r.URL, e.failStreak[r.Name], errorText(r)),
			Value:   float64(e.failStreak[r.Name]),
			FiredAt: now,
		}
		if e.tryFire(alert, now) {
			fired = append(fired, alert)
		}
	}
	return fired
}

func errorText(r health.Result) string {
	if r.Error != "" {
		return r.Error
	}
	return fmt.Sprintf("status %d", r.StatusCode)
}

// tryFire records the alert if its rule is outside cooldown.
// Caller must hold e.mu.
func (e *Engine) tryFire(alert Alert, now time.Time) bool {
	if last, ok := e.lastFired[alert.Rule]; ok && now.Sub(last) < e.rules.Cooldown() {
		return false
	}
	e.lastFired[alert.Rule] = now
	return true
}

// FailStreak reports the current consecutive-failure count for an
// endpoint (useful for dashboards and debugging).
func (e *Engine) FailStreak(name string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.failStreak[name]
}
