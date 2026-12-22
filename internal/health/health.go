// Package health performs HTTP health checks against configured
// endpoints.
package health

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/config"
)

// Result is the outcome of checking one endpoint once.
type Result struct {
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Healthy    bool      `json:"healthy"`
	StatusCode int       `json:"status_code"` // 0 when no response was received
	LatencyMS  float64   `json:"latency_ms"`
	Error      string    `json:"error,omitempty"`
	CheckedAt  time.Time `json:"checked_at"`
}

// Checker polls endpoints. The zero value is usable; Client may be
// replaced in tests.
type Checker struct {
	Client *http.Client
	Now    func() time.Time // overridable in tests
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now().UTC()
}

func (c *Checker) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return http.DefaultClient
}

// Check polls one endpoint with its configured timeout. A check is
// healthy when the response status equals ExpectedStatus, or (when
// ExpectedStatus is zero) when it is any 2xx/3xx status.
func (c *Checker) Check(ctx context.Context, ep config.Endpoint) Result {
	result := Result{Name: ep.Name, URL: ep.URL, CheckedAt: c.now()}
	ctx, cancel := context.WithTimeout(ctx, ep.Timeout())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.URL, nil)
	if err != nil {
		result.Error = fmt.Sprintf("build request: %v", err)
		return result
	}
	req.Header.Set("User-Agent", "devops-monitoring-tool/1.0")

	start := time.Now()
	resp, err := c.client().Do(req)
	result.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer resp.Body.Close()
	// Drain a bounded amount so the connection can be reused; the
	// body content itself is not inspected.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	result.StatusCode = resp.StatusCode
	if ep.Expected() != 0 {
		result.Healthy = resp.StatusCode == ep.Expected()
	} else {
		result.Healthy = resp.StatusCode >= 200 && resp.StatusCode < 400
	}
	if !result.Healthy {
		result.Error = fmt.Sprintf("unexpected status %d", resp.StatusCode)
	}
	return result
}

// CheckAll polls every endpoint concurrently and returns results in
// the same order as the input, so callers can rely on stable output.
func (c *Checker) CheckAll(ctx context.Context, endpoints []config.Endpoint) []Result {
	results := make([]Result, len(endpoints))
	var wg sync.WaitGroup
	for i, ep := range endpoints {
		wg.Add(1)
		go func(i int, ep config.Endpoint) {
			defer wg.Done()
			results[i] = c.Check(ctx, ep)
		}(i, ep)
	}
	wg.Wait()
	return results
}
