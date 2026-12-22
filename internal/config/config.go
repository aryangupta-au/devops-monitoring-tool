// Package config loads and validates the monitor configuration.
//
// Configuration is JSON (standard library only, so there is no YAML
// dependency). See config.example.json in the repository root.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// Endpoint is one HTTP target that the health checker polls.
type Endpoint struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	ExpectedStatus int    `json:"expected_status"`
}

// Timeout returns the per-request timeout, defaulting to 5 seconds.
func (e Endpoint) Timeout() time.Duration {
	if e.TimeoutSeconds <= 0 {
		return 5 * time.Second
	}
	return time.Duration(e.TimeoutSeconds) * time.Second
}

// Expected returns the HTTP status considered healthy. Zero means
// "any 2xx or 3xx response".
func (e Endpoint) Expected() int { return e.ExpectedStatus }

// AlertRules holds the thresholds used by the alerting engine.
// A threshold of zero disables that particular rule.
type AlertRules struct {
	CPUPercent          float64 `json:"cpu_percent"`
	MemoryPercent       float64 `json:"memory_percent"`
	DiskPercent         float64 `json:"disk_percent"`
	ConsecutiveFailures int     `json:"consecutive_failures"`
	CooldownSeconds     int     `json:"cooldown_seconds"`
}

// Cooldown returns how long a fired rule stays quiet before it may
// fire again. Defaults to five minutes.
func (r AlertRules) Cooldown() time.Duration {
	if r.CooldownSeconds <= 0 {
		return 5 * time.Minute
	}
	return time.Duration(r.CooldownSeconds) * time.Second
}

// FailuresRequired returns the number of consecutive failed health
// checks before an endpoint is reported as down. Defaults to 3.
func (r AlertRules) FailuresRequired() int {
	if r.ConsecutiveFailures <= 0 {
		return 3
	}
	return r.ConsecutiveFailures
}

// Config is the root configuration document.
type Config struct {
	ListenAddr             string     `json:"listen_addr"`
	CollectIntervalSeconds int        `json:"collect_interval_seconds"`
	HistoryFile            string     `json:"history_file"`
	HistoryMaxEntries      int        `json:"history_max_entries"`
	DiskPath               string     `json:"disk_path"`
	Endpoints              []Endpoint `json:"endpoints"`
	Alerts                 AlertRules `json:"alerts"`
}

// Default returns a sensible configuration that works with no file.
func Default() Config {
	return Config{
		ListenAddr:             ":8080",
		CollectIntervalSeconds: 30,
		HistoryFile:            "data/history.json",
		HistoryMaxEntries:      1000,
		DiskPath:               "/",
		Endpoints: []Endpoint{
			{Name: "local-dashboard", URL: "http://127.0.0.1:8080/api/health", TimeoutSeconds: 3},
		},
		Alerts: AlertRules{
			CPUPercent:          90,
			MemoryPercent:       90,
			DiskPercent:         85,
			ConsecutiveFailures: 3,
			CooldownSeconds:     300,
		},
	}
}

// CollectInterval returns the background collection period.
func (c Config) CollectInterval() time.Duration {
	if c.CollectIntervalSeconds <= 0 {
		return 30 * time.Second
	}
	return time.Duration(c.CollectIntervalSeconds) * time.Second
}

// Load reads a JSON config file. An empty path returns Default().
// Missing fields keep their default values, so a config file only
// needs to contain the settings being changed.
func Load(path string) (Config, error) {
	cfg := Default()
	if strings.TrimSpace(path) == "" {
		return cfg, cfg.Validate()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	// Decode over the defaults so omitted keys stay sensible.
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks the configuration for values that would make the
// monitor behave unpredictably.
func (c Config) Validate() error {
	var problems []string
	if strings.TrimSpace(c.ListenAddr) == "" {
		problems = append(problems, "listen_addr must not be empty")
	}
	if c.CollectIntervalSeconds < 0 {
		problems = append(problems, "collect_interval_seconds must not be negative")
	}
	if c.HistoryMaxEntries < 0 {
		problems = append(problems, "history_max_entries must not be negative")
	}
	for name, pct := range map[string]float64{
		"cpu_percent":    c.Alerts.CPUPercent,
		"memory_percent": c.Alerts.MemoryPercent,
		"disk_percent":   c.Alerts.DiskPercent,
	} {
		if pct < 0 || pct > 100 {
			problems = append(problems, fmt.Sprintf("alerts.%s must be between 0 and 100", name))
		}
	}
	seen := make(map[string]bool, len(c.Endpoints))
	for i, ep := range c.Endpoints {
		where := fmt.Sprintf("endpoints[%d]", i)
		if strings.TrimSpace(ep.Name) == "" {
			problems = append(problems, where+".name must not be empty")
		} else if seen[ep.Name] {
			problems = append(problems, fmt.Sprintf("%s.name %q is duplicated", where, ep.Name))
		}
		seen[ep.Name] = true
		u, err := url.Parse(ep.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			problems = append(problems, fmt.Sprintf("%s.url %q is not a valid http(s) URL", where, ep.URL))
		}
		if ep.TimeoutSeconds < 0 {
			problems = append(problems, where+".timeout_seconds must not be negative")
		}
		if ep.ExpectedStatus != 0 && (ep.ExpectedStatus < 100 || ep.ExpectedStatus > 599) {
			problems = append(problems, where+".expected_status must be a valid HTTP status code")
		}
	}
	if len(problems) > 0 {
		return errors.New("invalid config: " + strings.Join(problems, "; "))
	}
	return nil
}
