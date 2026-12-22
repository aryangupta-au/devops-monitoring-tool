// Command monitor runs the DevOps monitoring tool: it collects host
// metrics, polls configured HTTP endpoints, evaluates alert rules,
// persists history to a JSON file, and serves a dashboard plus REST
// API.
//
// Usage:
//
//	monitor [-config config.json]
//
// With no -config flag (or a missing default file) built-in defaults
// are used. See config.example.json for every available setting.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/alerts"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/api"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/config"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/health"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/metrics"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("monitor: %v", err)
	}
}

func run() error {
	configPath := flag.String("config", "", "path to JSON config file (optional)")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	history, err := store.Open(cfg.HistoryFile, cfg.HistoryMaxEntries)
	if err != nil {
		return err
	}

	server := api.New(
		cfg,
		metrics.NewCollector(cfg.DiskPath),
		&health.Checker{},
		alerts.NewEngine(cfg.Alerts),
		history,
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go collectLoop(ctx, server, cfg.CollectInterval())

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("dashboard and API listening on %s (collecting every %s, %d endpoints)",
			cfg.ListenAddr, cfg.CollectInterval(), len(cfg.Endpoints))
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		log.Print("shutdown signal received, stopping")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// collectLoop runs a cycle immediately, then on every tick, until
// the context is cancelled.
func collectLoop(ctx context.Context, server *api.Server, interval time.Duration) {
	runCycle := func() {
		cycleCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		if _, err := server.CollectCycle(cycleCtx); err != nil {
			log.Printf("collect cycle failed: %v", err)
		}
	}
	runCycle()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCycle()
		}
	}
}
