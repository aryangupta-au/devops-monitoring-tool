package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/alerts"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/config"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/health"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/metrics"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/store"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	// A real local endpoint for the health checker to poll.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	cfg := config.Default()
	cfg.Endpoints = []config.Endpoint{{Name: "target", URL: target.URL}}
	history, err := store.Open(filepath.Join(t.TempDir(), "history.json"), 10)
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, metrics.NewCollector(t.TempDir()), &health.Checker{},
		alerts.NewEngine(cfg.Alerts), history)
}

func get(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}

func TestDashboardAndAssets(t *testing.T) {
	handler := testServer(t).Handler()
	recorder := get(t, handler, "/")
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "DevOps Monitoring Tool") {
		t.Fatalf("dashboard: code %d", recorder.Code)
	}
	for _, path := range []string{"/styles.css", "/app.js"} {
		if recorder := get(t, handler, path); recorder.Code != http.StatusOK || recorder.Body.Len() == 0 {
			t.Fatalf("%s: code %d, empty=%v", path, recorder.Code, recorder.Body.Len() == 0)
		}
	}
}

func TestHealthAndMetricsEndpoints(t *testing.T) {
	handler := testServer(t).Handler()

	recorder := get(t, handler, "/api/health")
	var healthBody map[string]any
	if err := json.NewDecoder(recorder.Body).Decode(&healthBody); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if healthBody["status"] != "ok" {
		t.Fatalf("health status = %v", healthBody["status"])
	}

	recorder = get(t, handler, "/api/metrics")
	var snapshot metrics.Snapshot
	if err := json.NewDecoder(recorder.Body).Decode(&snapshot); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if snapshot.CPU.Cores < 1 || snapshot.Timestamp.IsZero() {
		t.Fatalf("snapshot incomplete: %+v", snapshot)
	}
}

func TestCollectThenHistoryAndAlerts(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/collect", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("collect: code %d body %s", recorder.Code, recorder.Body.String())
	}
	var record store.Record
	if err := json.NewDecoder(recorder.Body).Decode(&record); err != nil {
		t.Fatalf("decode record: %v", err)
	}
	if len(record.Health) != 1 || !record.Health[0].Healthy {
		t.Fatalf("expected one healthy endpoint in record: %+v", record.Health)
	}

	recorder = get(t, handler, "/api/history?limit=5")
	var historyBody struct {
		Records []store.Record `json:"records"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&historyBody); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(historyBody.Records) != 1 {
		t.Fatalf("history should hold the collected record, got %d", len(historyBody.Records))
	}

	if recorder := get(t, handler, "/api/history?limit=abc"); recorder.Code != http.StatusBadRequest {
		t.Fatalf("bad limit should be 400, got %d", recorder.Code)
	}

	recorder = get(t, handler, "/api/alerts")
	var alertsBody struct {
		Alerts []alerts.Alert `json:"alerts"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&alertsBody); err != nil {
		t.Fatalf("decode alerts: %v", err)
	}
	if alertsBody.Alerts == nil {
		t.Fatal("alerts should serialise as [] rather than null")
	}
}

func TestMethodNotAllowed(t *testing.T) {
	handler := testServer(t).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/metrics", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /api/metrics = %d, want 405", recorder.Code)
	}
}
