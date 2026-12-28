package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/daemon"
)

// Card #479: `onlybash stop` does not throw away a conversation that is only in
// memory, because the disk is full, without a word.
func TestStopKeepsWhatIsNotSaved(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	info := map[string]any{"version": "test", "unsaved": map[string]string{"reason": "the disk is full", "remedy": "free some space"}}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(info) }))
	defer h.Close()
	if err := daemonManager().WriteLock(daemon.Lock{PID: os.Getpid(), URL: h.URL}); err != nil {
		t.Fatal(err)
	}
	err := refuseUnsaved(context.Background(), "stop", 0)
	if err == nil || !strings.Contains(err.Error(), "because the disk is full. Please free some space") || !strings.Contains(err.Error(), "`onlybash stop --force`") {
		t.Errorf("%v", err)
	}
	delete(info, "unsaved")
	if err := refuseUnsaved(context.Background(), "stop", 0); err != nil {
		t.Errorf("all is saved: %v", err)
	}
	h.Close()
	if err := refuseUnsaved(context.Background(), "stop", 0); err != nil {
		t.Errorf("no answer: %v", err)
	}
}
