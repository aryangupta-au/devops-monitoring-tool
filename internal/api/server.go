// Package api exposes the monitor over HTTP: a JSON REST API plus
// the embedded dashboard.
//
// Routes:
//
//	GET  /                dashboard HTML
//	GET  /styles.css      dashboard stylesheet
//	GET  /app.js          dashboard script
//	GET  /api/health      liveness probe for this process
//	GET  /api/metrics     collect and return a fresh snapshot
//	GET  /api/endpoints   run health checks now and return results
//	GET  /api/history     stored records (?limit=N, default 100)
//	GET  /api/alerts      alerts from recent history
//	GET  /api/config      effective configuration (no secrets exist)
//	POST /api/collect     run one full collect/check/alert/store cycle
package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/alerts"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/config"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/health"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/metrics"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/store"
	"github.com/aryangupta-au/devops-monitoring-tool/web"
)

// Server wires the collector, checker, alert engine and store
// behind an http.Handler.
type Server struct {
	cfg       config.Config
	collector *metrics.Collector
	checker   *health.Checker
	engine    *alerts.Engine
	store     *store.Store
	startedAt time.Time

	mu         sync.Mutex // serialises collection cycles
	lastHealth []health.Result
}

// New builds a Server from its dependencies.
func New(cfg config.Config, collector *metrics.Collector, checker *health.Checker,
	engine *alerts.Engine, history *store.Store) *Server {
	return &Server{
		cfg:       cfg,
		collector: collector,
		checker:   checker,
		engine:    engine,
		store:     history,
		startedAt: time.Now().UTC(),
	}
}

// Handler returns the routed HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleDashboard)
	mux.HandleFunc("GET /styles.css", s.handleAsset("styles.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /app.js", s.handleAsset("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/metrics", s.handleMetrics)
	mux.HandleFunc("GET /api/endpoints", s.handleEndpoints)
	mux.HandleFunc("GET /api/history", s.handleHistory)
	mux.HandleFunc("GET /api/alerts", s.handleAlerts)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("POST /api/collect", s.handleCollect)
	return logRequests(mux)
}

// CollectCycle runs one full monitoring cycle: collect metrics,
// check endpoints, evaluate alerts, persist the record. It is used
// by the background ticker in main and by POST /api/collect.
func (s *Server) CollectCycle(ctx context.Context) (store.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := s.collector.Collect()
	results := s.checker.CheckAll(ctx, s.cfg.Endpoints)
	fired := s.engine.Evaluate(snapshot, results)
	record := store.Record{
		Timestamp: snapshot.Timestamp,
		Snapshot:  snapshot,
		Health:    results,
		Alerts:    fired,
	}
	s.lastHealth = results
	if err := s.store.Append(record); err != nil {
		return record, err
	}
	for _, alert := range fired {
		log.Printf("ALERT [%s] %s", alert.Severity, alert.Message)
	}
	return record, nil
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	s.serveAsset(w, "dashboard.html", "text/html; charset=utf-8")
}

func (s *Server) handleAsset(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.serveAsset(w, name, contentType)
	}
}

func (s *Server) serveAsset(w http.ResponseWriter, name, contentType string) {
	data, err := fs.ReadFile(web.Assets, name)
	if err != nil {
		http.Error(w, "asset not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"started_at":     s.startedAt,
		"uptime_seconds": time.Since(s.startedAt).Seconds(),
		"history_records": s.store.Len(),
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.collector.Collect())
}

func (s *Server) handleEndpoints(w http.ResponseWriter, r *http.Request) {
	results := s.checker.CheckAll(r.Context(), s.cfg.Endpoints)
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "limit must be a non-negative integer",
			})
			return
		}
		limit = parsed
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": s.store.List(limit)})
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	var recent []alerts.Alert
	for _, record := range s.store.List(200) {
		recent = append(recent, record.Alerts...)
	}
	if recent == nil {
		recent = []alerts.Alert{}
	}
	if len(recent) > 50 {
		recent = recent[len(recent)-50:]
	}
	writeJSON(w, http.StatusOK, map[string]any{"alerts": recent})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg)
}

func (s *Server) handleCollect(w http.ResponseWriter, r *http.Request) {
	record, err := s.CollectCycle(r.Context())
	if err != nil {
		log.Printf("collect cycle: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "failed to persist collection record",
		})
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("encode response: %v", err)
	}
}

// logRequests logs method, path, status and duration for each
// request — enough to debug, without logging headers or bodies.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, recorder.status,
			time.Since(start).Round(time.Millisecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}
