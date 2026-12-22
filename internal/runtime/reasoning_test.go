package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// thinkingServer is a chat-completions server that, as DeepSeek documents,
// answers 400 when a request with tools lacks the reasoning of an earlier
// reply. It calls bash until a conversation turn has two results.
type thinkingServer struct {
	*httptest.Server
	stream    bool
	calls     int
	disabled  int // requests with thinking turned off
	wantTexts []string
}

func newThinkingServer(t *testing.T, stream bool) *thinkingServer {
	s := &thinkingServer{stream: stream}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools    []any
			Messages []struct {
				Role      string
				Reasoning *string `json:"reasoning_content"`
			}
			Thinking struct{ Type string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		off := body.Thinking.Type == "disabled"
		if off {
			s.disabled++
		}
		assistants, results := 0, 0
		for _, m := range body.Messages {
			switch m.Role {
			case "user":
				results = 0
			case "tool":
				results++
			case "assistant":
				if !off && len(body.Tools) > 0 && (m.Reasoning == nil || *m.Reasoning != s.wantTexts[assistants]) {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"error":{"message":"The reasoning_content in the thinking mode must be passed back to the API."}}`)
					return
				}
				assistants++
			}
		}
		s.calls++
		msg := map[string]any{"role": "assistant"}
		if !off {
			text := fmt.Sprintf("SECRET-THOUGHT %d \"<é>\" 🙂", s.calls)
			s.wantTexts = append(s.wantTexts, text)
			msg["reasoning_content"] = text
		}
		if results < 2 {
			msg["tool_calls"] = []any{map[string]any{"index": 0, "id": fmt.Sprintf("c%d", s.calls), "type": "function",
				"function": map[string]any{"name": "bash", "arguments": `{"command":"true"}`}}}
		} else {
			msg["content"] = "all done"
		}
		choice := map[string]any{"index": 0, "finish_reason": "stop", "message": msg}
		if s.stream {
			choice["delta"] = msg
			delete(choice, "message")
		}
		data, _ := json.Marshal(map[string]any{"choices": []any{choice}})
		if s.stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", data)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *thinkingServer) provider(t *testing.T) model.Provider {
	p, err := model.NewFromConfig(model.ProviderConfig{
		Name: "deepseek", Wire: model.WireOpenAI, BaseURL: s.URL, Model: "m",
		Reasoning: model.ReasoningConfig{Replay: model.ReplayContent, Off: map[string]any{"thinking": map[string]any{"type": "disabled"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// nextRun is another run of the same session, as after a daemon restart.
func nextRun(t *testing.T, prev *testRun, p model.Provider) *testRun {
	next := newTestRun(t)
	next.cfg.Provider = p
	next.cfg.Workspace = prev.workdir
	next.cfg.Session = prev.cfg.Session
	next.cfg.TranscriptPath = prev.cfg.TranscriptPath
	return next
}

// S55-1, S55-8: a run with two tool calls and an answer passes on a server
// that insists on the reasoning, and so does the next run, which reads it
// back from the saved transcript.
func TestReasoningSentBackAcrossRuns(t *testing.T) {
	t.Parallel()
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) {
			t.Parallel()
			srv := newThinkingServer(t, stream)
			first := newTestRun(t)
			first.cfg.Provider = srv.provider(t)
			second := nextRun(t, first, first.cfg.Provider)
			for _, run := range []*testRun{first, second} {
				res, err := run.engine.Run(context.Background(), run.cfg)
				if err != nil || res.Output != "all done" {
					t.Fatalf("%+v %v", res, err)
				}
				if run.hasEvent("model.reasoning_off") {
					t.Fatal("reasoning was turned off")
				}
				events, _ := json.Marshal(run.events)
				if strings.Contains(string(events), "SECRET-THOUGHT") {
					t.Fatal("reasoning in an event")
				}
			}
			if srv.calls != 6 || srv.disabled != 0 {
				t.Fatalf("%d calls, %d with thinking off", srv.calls, srv.disabled)
			}
		})
	}
}

// S55-6: a session with replies from an older version goes on with thinking
// off, and says so once per run.
func TestReasoningOffForOldSession(t *testing.T) {
	t.Parallel()
	srv := newThinkingServer(t, true)
	run := newTestRun(t)
	run.cfg.Provider = srv.provider(t)
	old := runtime.NewTranscript(run.cfg.TranscriptPath)
	old.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: "before"})
	old.Append(runtime.TranscriptEntry{Role: model.RoleAssistant, Content: "answer"})
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	for i, r := range []*testRun{run, nextRun(t, run, run.cfg.Provider)} {
		if _, err := r.engine.Run(context.Background(), r.cfg); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, k := range r.eventTypes() {
			if k == "model.reasoning_off" {
				n++
			}
		}
		// The three replies of the first run have none either.
		if ev := r.eventOfType("model.reasoning_off"); n != 1 || ev.Data["missing"] != 1+3*i || ev.Data["turn"] == nil {
			t.Fatalf("run %d: %d events, %+v", i, n, ev)
		}
	}
	if srv.disabled != 6 {
		t.Fatalf("%d requests with thinking off, want 6", srv.disabled)
	}
}

// S55-7: nothing is stored for a provider without the setting.
func TestReasoningNotStoredWithoutSetting(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"hi","reasoning_content":"SECRET-THOUGHT"}}]}`)
	}))
	defer srv.Close()
	p, err := model.NewFromConfig(model.ProviderConfig{Name: "x", Wire: model.WireOpenAI, BaseURL: srv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	run := newTestRun(t)
	run.cfg.Provider = p
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(run.cfg.TranscriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "reasoning") || strings.Contains(string(data), "SECRET") {
		t.Fatalf("stored: %s", data)
	}
}

// Entries the model rewrites with the transcript tool lose their reasoning,
// even when it supplies some.
func TestTranscriptReplaceDropsReasoning(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("r1", "transcript", map[string]any{"action": "replace", "entries": []any{
			map[string]any{"role": "assistant", "content": "rewritten", "reasoning": map[string]any{"text": "made up", "provider": "p", "model": "m"}},
		}})),
		textTurn("done", model.Usage{}),
	)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(run.cfg.TranscriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "rewritten") || strings.Contains(string(data), "made up") {
		t.Fatalf("transcript %s", data)
	}
}
