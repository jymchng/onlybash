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

// maxEffortLevel in the place of a level of one's own is told in every
// conversation, once; and when no level is left to send, that the default may
// be above it (card #539).
func TestEffortLimitIsToldPerConversation(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		takes, used string
		off         int // events in a conversation
	}{"the limit is sent": {`"high"`, "high", 1}, "nothing is taken": {``, "", 2}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Effort string `json:"reasoning_effort"`
				}
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &body)
				sent = append(sent, body.Effort)
				w.Header().Set("Content-Type", "application/json")
				if body.Effort != "" && !strings.Contains(c.takes, body.Effort) {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"error":{"message":"Invalid value: '`+body.Effort+`'. Supported values are: 'max'.","param":"reasoning_effort"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
			}))
			t.Cleanup(srv.Close)
			p, err := model.NewFromConfig(model.ProviderConfig{Name: "gw-" + name, Wire: model.WireOpenAI, BaseURL: srv.URL, Model: "m", APIKey: "k"})
			if err != nil {
				t.Fatal(err)
			}
			first := newTestRun(t)
			other := newTestRun(t)
			first.cfg.Provider, other.cfg.Provider = p, p
			for id, r := range map[string]*testRun{"one": first, "two": other} {
				own := *r.cfg.Session
				own.ID = "ses_" + name + id
				r.cfg.Session = &own
			}
			for i, r := range []*testRun{first, nextRun(t, first, p), other} {
				if r.cfg.Task.Metadata == nil {
					r.cfg.Task.Metadata = map[string]string{}
				}
				r.cfg.Task.Metadata["effort"] = "turbo"
				r.cfg.EffortCap = func(string) string { return "high" }
				if _, err := r.engine.Run(context.Background(), r.cfg); err != nil {
					t.Fatal(err)
				}
				n := 0
				for _, k := range r.eventTypes() {
					if k == "model.effort_off" {
						n++
					}
				}
				if want := []int{c.off, 0, c.off}[i]; n != want {
					t.Errorf("run %d: %d events, want %d: %v, %+v, sent %v", i, n, want, r.eventTypes(), r.eventOfType("model.effort_off").Data, sent)
				}
				if i != 1 {
					used, _ := r.eventOfType("model.effort_off").Data["used"].(string)
					if ev := r.eventOfType("model.effort_off"); ev.Data["limit"] != "high" || used != c.used {
						t.Errorf("run %d: %+v", i, ev.Data)
					}
				}
			}
			if sent[0] != "high" {
				t.Errorf("sent %v", sent)
			}
		})
	}
}
