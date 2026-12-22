package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		APIAddr:   "127.0.0.1:0",
		MachineID: "machine-test",
		DataDir:   t.TempDir(),
		Transport: "memory",
		LeaseTTL:  30 * time.Second,
		Executor:  "none",
		Provider:  "fake",
		Model:     "fake-1",
	}
}

func TestDataDirCreatesDirectory(t *testing.T) {
	cfg := testConfig(t)
	s := &Server{Config: cfg}
	dir, err := s.DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}
	if dir == "" {
		t.Fatal("empty data dir")
	}
	// Second call is idempotent.
	if _, err := s.DataDir(); err != nil {
		t.Fatalf("DataDir second call: %v", err)
	}
}

func TestFirstNonEmpty(t *testing.T) {
	t.Parallel()
	if got := firstNonEmpty("", "", "x", "y"); got != "x" {
		t.Fatalf("got %q", got)
	}
	if got := firstNonEmpty(); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestAssembleServer(t *testing.T) {
	cfg := testConfig(t)
	srv, err := New(context.Background(), cfg, Options{Version: "test"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status %d", resp.StatusCode)
	}
}

// S63-12: an active schedule keeps the daemon up; paused and ended ones do
// not.
func TestIdleForWithSchedules(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	if w.srv.IdleFor() == 0 {
		t.Fatal("idle without schedules")
	}
	id := w.schedule(core.ScheduleRequest{EverySeconds: 3600})
	if d := w.srv.IdleFor(); d != 0 {
		t.Fatalf("active: idle for %v", d)
	}
	if _, err := w.srv.schedules.Pause(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if w.srv.IdleFor() == 0 {
		t.Fatal("a paused schedule keeps the daemon up")
	}
	s := w.get(id)
	s.Version, s.Status = s.Version+1, core.ScheduleEnded
	if err := w.srv.Store.UpdateSchedule(context.Background(), s, s.Version-1); err != nil {
		t.Fatal(err)
	}
	if w.srv.IdleFor() == 0 {
		t.Fatal("an ended schedule keeps the daemon up")
	}
}
