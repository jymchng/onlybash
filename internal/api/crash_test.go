package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/store"
)

type panicStore struct{ *store.Memory }

func (panicStore) GetTask(context.Context, string) (*core.Task, error) {
	panic("my prompt sk-fake")
}

func TestPanicInARequestIsAnsweredAndLogged(t *testing.T) {
	dir := t.TempDir()
	s := newServer(Deps{Store: panicStore{store.NewMemory()}, Crashes: &crash.Log{Dir: dir}})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/tasks/tsk_1", nil))
	logs, _ := filepath.Glob(filepath.Join(dir, "crash-*.log"))
	if w.Code != 500 || len(logs) != 1 || !strings.Contains(w.Body.String(), "internal_error") || !strings.Contains(w.Body.String(), filepath.Base(logs[0])) {
		t.Fatalf("%d %s, logs %q", w.Code, w.Body, logs)
	}
	b, _ := os.ReadFile(logs[0])
	if strings.Contains(string(b)+w.Body.String(), "sk-fake") || !strings.Contains(string(b), "/v1/tasks/{task_id}") {
		t.Fatalf("%s\n%s", w.Body, b)
	}
}

func TestAbortedResponseStaysAborted(t *testing.T) {
	defer func() {
		if v := recover(); v != http.ErrAbortHandler {
			t.Errorf("recovered %v", v)
		}
	}()
	h := (&Server{}).recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}
