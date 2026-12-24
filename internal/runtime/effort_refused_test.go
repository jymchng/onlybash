package runtime_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// A run whose provider refuses the effort goes on without it, and one event
// says so, in the first run only (card #321).
func TestEffortRefusedIsToldOnce(t *testing.T) {
	t.Parallel()
	refused := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(raw), `"output_config"`) {
			refused++
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Unsupported parameters: output_config"}}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"content": []any{map[string]any{"type": "text", "text": "done"}}, "stop_reason": "end_turn"})
	}))
	t.Cleanup(srv.Close)
	p, err := model.NewFromConfig(model.ProviderConfig{Name: "gw-told-once", Wire: model.WireAnthropic, BaseURL: srv.URL, Model: "m", KeyOptional: true})
	if err != nil {
		t.Fatal(err)
	}
	run := newTestRun(t)
	run.cfg.Provider = p
	for i, r := range []*testRun{run, nextRun(t, run, p)} {
		if r.cfg.Task.Metadata == nil {
			r.cfg.Task.Metadata = map[string]string{}
		}
		r.cfg.Task.Metadata["effort"] = "low"
		if _, err := r.engine.Run(context.Background(), r.cfg); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, k := range r.eventTypes() {
			if k == "model.effort_off" {
				n++
			}
		}
		if n != 1-i {
			t.Fatalf("run %d: %d events, want %d", i, n, 1-i)
		}
		if u := r.eventOfType("context.usage"); u.Data["effort_refused"] != true || u.Data["effort"] != "low" {
			t.Fatalf("run %d: context.usage %+v", i, u.Data)
		}
		if i == 0 {
			if ev := r.eventOfType("model.effort_off"); ev.Data["provider"] != "gw-told-once" || ev.Data["effort"] != "low" || ev.Data["model"] == "" {
				t.Fatalf("event %+v", ev.Data)
			}
		}
	}
	if refused != 1 {
		t.Fatalf("%d requests with an effort, want 1", refused)
	}
}
