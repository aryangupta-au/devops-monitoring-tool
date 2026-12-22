package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultIsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatalf("default config should validate: %v", err)
	}
}

func TestLoadEmptyPathReturnsDefaults(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load(\"\"): %v", err)
	}
	if cfg.ListenAddr != ":8080" || cfg.CollectInterval() != 30*time.Second {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadMergesOverDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{
		"listen_addr": ":9090",
		"endpoints": [
			{"name": "api", "url": "https://example.com/health", "expected_status": 200}
		],
		"alerts": {"cpu_percent": 75}
	}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != ":9090" {
		t.Errorf("listen_addr = %q, want :9090", cfg.ListenAddr)
	}
	if cfg.HistoryFile != Default().HistoryFile {
		t.Errorf("omitted history_file should keep default, got %q", cfg.HistoryFile)
	}
	if len(cfg.Endpoints) != 1 || cfg.Endpoints[0].Timeout() != 5*time.Second {
		t.Errorf("endpoint timeout should default to 5s: %+v", cfg.Endpoints)
	}
	if cfg.Alerts.CPUPercent != 75 || cfg.Alerts.FailuresRequired() != 3 {
		t.Errorf("alerts not merged as expected: %+v", cfg.Alerts)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("expected error for missing config file")
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	cases := map[string]func(*Config){
		"empty listen addr":   func(c *Config) { c.ListenAddr = "" },
		"threshold over 100":  func(c *Config) { c.Alerts.DiskPercent = 101 },
		"duplicate endpoints": func(c *Config) { c.Endpoints = append(c.Endpoints, c.Endpoints[0]) },
		"bad endpoint url": func(c *Config) {
			c.Endpoints = []Endpoint{{Name: "x", URL: "ftp://example.com"}}
		},
		"bad expected status": func(c *Config) {
			c.Endpoints = []Endpoint{{Name: "x", URL: "http://example.com", ExpectedStatus: 99}}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := Default()
			mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
