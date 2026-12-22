package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/config"
)

func TestCheckHealthy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got == "" {
			t.Error("expected a User-Agent header")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	checker := &Checker{}
	result := checker.Check(context.Background(), config.Endpoint{Name: "ok", URL: server.URL})
	if !result.Healthy || result.StatusCode != http.StatusOK || result.Error != "" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.LatencyMS < 0 {
		t.Fatalf("latency should not be negative: %v", result.LatencyMS)
	}
}

func TestCheckUnhealthyStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	checker := &Checker{}
	result := checker.Check(context.Background(), config.Endpoint{Name: "bad", URL: server.URL})
	if result.Healthy || result.StatusCode != 500 || result.Error == "" {
		t.Fatalf("expected unhealthy 500 result, got %+v", result)
	}
}

func TestCheckExpectedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	checker := &Checker{}
	ep := config.Endpoint{Name: "created", URL: server.URL, ExpectedStatus: http.StatusNoContent}
	if result := checker.Check(context.Background(), ep); !result.Healthy {
		t.Fatalf("204 should be healthy when expected, got %+v", result)
	}
	ep.ExpectedStatus = http.StatusOK
	if result := checker.Check(context.Background(), ep); result.Healthy {
		t.Fatalf("204 should be unhealthy when 200 is expected, got %+v", result)
	}
}

func TestCheckTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	checker := &Checker{}
	// TimeoutSeconds is whole seconds in config; use a cancelled
	// context to exercise the same failure path quickly.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	result := checker.Check(ctx, config.Endpoint{Name: "slow", URL: server.URL, TimeoutSeconds: 5})
	if result.Healthy || result.Error == "" {
		t.Fatalf("expected timeout failure, got %+v", result)
	}
}

func TestCheckAllPreservesOrder(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer bad.Close()

	checker := &Checker{}
	results := checker.CheckAll(context.Background(), []config.Endpoint{
		{Name: "first", URL: ok.URL},
		{Name: "second", URL: bad.URL},
		{Name: "third", URL: ok.URL},
	})
	if len(results) != 3 || results[0].Name != "first" || results[1].Name != "second" || results[2].Name != "third" {
		t.Fatalf("order not preserved: %+v", results)
	}
	if !results[0].Healthy || results[1].Healthy || !results[2].Healthy {
		t.Fatalf("health flags wrong: %+v", results)
	}
}
