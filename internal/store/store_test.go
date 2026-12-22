package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aryangupta-au/devops-monitoring-tool/internal/metrics"
)

func recordAt(minute int) Record {
	ts := time.Date(2026, 12, 22, 10, minute, 0, 0, time.UTC)
	return Record{
		Timestamp: ts,
		Snapshot:  metrics.Snapshot{Timestamp: ts, Hostname: "test-host"},
	}
}

func TestAppendListAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "history.json")
	s, err := Open(path, 10)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Append(recordAt(i)); err != nil {
			t.Fatalf("Append %d: %v", i, err)
		}
	}
	if s.Len() != 3 {
		t.Fatalf("Len = %d, want 3", s.Len())
	}
	if got := s.List(2); len(got) != 2 || got[0].Timestamp.Minute() != 1 {
		t.Fatalf("List(2) should return the newest two, got %+v", got)
	}
	latest, ok := s.Latest()
	if !ok || latest.Timestamp.Minute() != 2 {
		t.Fatalf("Latest wrong: %+v ok=%v", latest, ok)
	}

	reopened, err := Open(path, 10)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Len() != 3 || reopened.List(0)[0].Snapshot.Hostname != "test-host" {
		t.Fatalf("history did not survive reload: %+v", reopened.List(0))
	}
}

func TestPruning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s, err := Open(path, 3)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := s.Append(recordAt(i)); err != nil {
			t.Fatal(err)
		}
	}
	records := s.List(0)
	if len(records) != 3 || records[0].Timestamp.Minute() != 2 || records[2].Timestamp.Minute() != 4 {
		t.Fatalf("expected newest 3 records retained, got %+v", records)
	}
}

func TestOpenCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, 10); err == nil {
		t.Fatal("corrupt history should be an error, not silently discarded")
	}
}

func TestEmptyStore(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "history.json"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Latest(); ok {
		t.Fatal("empty store should have no latest record")
	}
	if got := s.List(10); len(got) != 0 {
		t.Fatalf("empty store List = %+v", got)
	}
}
