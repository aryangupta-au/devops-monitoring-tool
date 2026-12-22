// Package store persists monitoring history to a JSON file.
//
// The file holds a JSON array of records, oldest first. Writes are
// atomic (write to a temporary file, then rename) so a crash
// mid-write cannot corrupt the history. This is deliberately simple:
// it suits a single-host tool and needs no database. For multi-host
// or long-retention use, swap this package for a real time-series
// store behind the same interface.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/alerts"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/health"
	"github.com/aryangupta-au/devops-monitoring-tool/internal/metrics"
)

// Record is one collection cycle: the snapshot, the health results
// observed at the same time, and any alerts that fired.
type Record struct {
	Timestamp time.Time        `json:"timestamp"`
	Snapshot  metrics.Snapshot `json:"snapshot"`
	Health    []health.Result  `json:"health,omitempty"`
	Alerts    []alerts.Alert   `json:"alerts,omitempty"`
}

// Store is a concurrency-safe JSON-file history store.
type Store struct {
	path       string
	maxEntries int

	mu      sync.Mutex
	records []Record
}

// Open loads (or initialises) the history file at path. A missing
// file starts empty; a corrupt file is an error rather than being
// silently discarded, so data loss is never hidden. maxEntries <= 0
// means the default of 1000.
func Open(path string, maxEntries int) (*Store, error) {
	if maxEntries <= 0 {
		maxEntries = 1000
	}
	s := &Store{path: path, maxEntries: maxEntries}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("read history: %w", err)
	case len(data) == 0:
		return s, nil
	}
	if err := json.Unmarshal(data, &s.records); err != nil {
		return nil, fmt.Errorf("parse history %s: %w", path, err)
	}
	return s, nil
}

// Append adds a record, prunes to the configured maximum, and
// persists the file.
func (s *Store) Append(record Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if record.Timestamp.IsZero() {
		record.Timestamp = record.Snapshot.Timestamp
	}
	s.records = append(s.records, record)
	if len(s.records) > s.maxEntries {
		s.records = append([]Record(nil), s.records[len(s.records)-s.maxEntries:]...)
	}
	return s.persistLocked()
}

// List returns up to limit most recent records, oldest first.
// limit <= 0 returns everything retained.
func (s *Store) List(limit int) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := 0
	if limit > 0 && len(s.records) > limit {
		start = len(s.records) - limit
	}
	out := make([]Record, len(s.records)-start)
	copy(out, s.records[start:])
	return out
}

// Latest returns the most recent record, if any.
func (s *Store) Latest() (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) == 0 {
		return Record{}, false
	}
	return s.records[len(s.records)-1], true
}

// Len reports how many records are retained.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

func (s *Store) persistLocked() error {
	data, err := json.MarshalIndent(s.records, "", "  ")
	if err != nil {
		return fmt.Errorf("encode history: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create history directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".history-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary history file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write history: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close history: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace history file: %w", err)
	}
	return nil
}
