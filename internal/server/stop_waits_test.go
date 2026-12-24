package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A server that has stopped starts nothing more, and nothing it started still
// writes: whoever stopped it may delete its folder.
func TestNothingRunsAfterTheStop(t *testing.T) {
	out := filepath.Join(t.TempDir(), "late")
	srv := budgetServer(t, nil, `,"defaultSessionBudgetUsd":0.5,"budgetExceededCommand":"sleep 0.3; echo x > '`+filepath.ToSlash(out)+`'"`, nil)
	budgetTurn(t, srv, 1, 0, core.ExecutionConfig{})
	if got := budgetTurn(t, srv, 2, 0, core.ExecutionConfig{}); got.State != core.TaskFailed {
		t.Fatalf("%s: the budget is spent", got.State)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/agents/agt_test/tasks", strings.NewReader(`{"input":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	if srv.Handler().ServeHTTP(w, r); w.Code != http.StatusAccepted {
		t.Fatal(w.Code, w.Body)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("the stop did not wait for budgetExceededCommand: %v", err)
	}
	if n := srv.executor.Active(); n != 0 {
		t.Errorf("%d tasks run", n)
	}
	if err := srv.executor.Run(context.Background(), "tsk_1"); err == nil || !strings.Contains(err.Error(), "stopping") {
		t.Errorf("a task started after the stop: %v", err)
	}
}
