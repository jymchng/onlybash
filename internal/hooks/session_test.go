package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

func TestSessionEventOutcomes(t *testing.T) {
	for _, c := range []struct {
		name, event, matcher, kind, script, extra string
		decision                                  Decision
		context, title, outcome, said             string
	}{
		{name: "start text", event: SessionStart, kind: "startup", script: "echo on call: Ann", context: "on call: Ann", outcome: "ok"},
		{name: "start matcher", event: SessionStart, matcher: "resume|clear", kind: "clear", script: "echo x", context: "x", outcome: "ok"},
		{name: "start other source", event: SessionStart, matcher: "resume|clear", kind: "startup", script: "echo x"},
		{name: "start JSON", event: SessionStart, kind: "fork", script: `echo '{"systemMessage":"hi","hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"c","sessionTitle":"T"}}'`,
			context: "c", title: "T", outcome: "ok", said: "hi"},
		{name: "start exit 2 blocks nothing", event: SessionStart, kind: "startup", script: "echo no vpn >&2; exit 2", outcome: "error", said: "failed (exit code 2): no vpn"},
		{name: "start block blocks nothing", event: SessionStart, kind: "startup", script: `echo '{"decision":"block","reason":"r"}'`, outcome: "ok"},
		{name: "start fails open", event: SessionStart, kind: "startup", script: "exit 1", extra: `,"onFailure":"block"`, outcome: "error", said: "exit code 1"},
		{name: "start hangs", event: SessionStart, kind: "startup", script: "sleep 5", extra: `,"timeout":0.2`, outcome: "timeout", said: "stopped after 200ms, its time limit"},
		{name: "end", event: SessionEnd, matcher: "clear", kind: "clear", script: "echo dropped", outcome: "ok"},
		{name: "end other reason", event: SessionEnd, matcher: "clear", kind: "other", script: "echo dropped"},
		{name: "end exit 2", event: SessionEnd, kind: "other", script: "echo oops >&2; exit 2", outcome: "error", said: "oops"},
		{name: "compact text", event: PreCompact, matcher: "auto", kind: "auto", script: "echo keep the ids", context: "keep the ids", outcome: "ok"},
		{name: "compact exit 2", event: PreCompact, kind: "manual", script: "echo not now >&2; exit 2", decision: Block, outcome: "block"},
		{name: "compact block", event: PreCompact, kind: "manual", script: `echo '{"decision":"block","reason":"r","systemMessage":"m"}'`, decision: Block, outcome: "block"},
		{name: "compact fails closed", event: PreCompact, kind: "auto", script: "exit 1", extra: `,"onFailure":"block"`, decision: Block, outcome: "error", said: "exit code 1"},
		{name: "notification", event: Notification, matcher: "idle_prompt", kind: "idle_prompt", script: `echo '{"systemMessage":"m"}'; exit 2`, outcome: "error"},
		{name: "failure", event: StopFailure, matcher: "rate_limit|server_error", kind: "server_error", script: `echo '{"decision":"block","reason":"r","systemMessage":"m"}'`, outcome: "ok"},
		{name: "failure other", event: StopFailure, matcher: "rate_limit", kind: "server_error", script: "exit 0"},
		{name: "failure, a list with a comma is an expression", event: StopFailure, matcher: "rate_limit,server_error", kind: "server_error", script: "exit 0"},
		{name: "failure exit 2 blocks nothing", event: StopFailure, kind: "unknown", script: "echo no >&2; exit 2", extra: `,"onFailure":"block"`, outcome: "error"},
		{name: "notification other", event: Notification, matcher: "idle_prompt", kind: "permission_prompt", script: "exit 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			r := w.ready(hook(c.event, c.matcher, command(c.script)+c.extra))
			var l log
			out := r.Run(context.Background(), Request{Event: c.event, Kind: c.kind}, l.emit)
			if out.Decision != c.decision || strings.Join(out.Context, "|") != c.context || out.Title != c.title {
				t.Errorf("outcome %+v", out)
			}
			if got := l.outcome(); got != c.outcome {
				t.Errorf("hook.finished outcome %q, want %q", got, c.outcome)
			}
			said := ""
			if n := len(l.events); n > 0 {
				said, _ = l.events[n-1]["message"].(string)
			}
			if !strings.Contains(said, c.said) || c.said == "" && said != "" {
				t.Errorf("said %q, want %q", said, c.said)
			}
		})
	}
}

func TestSessionEventInput(t *testing.T) {
	for _, c := range []struct {
		req  Request
		want string // JSON
	}{
		{Request{Event: SessionStart, Kind: "resume", SessionTitle: "T", SinceResponse: 60, ContextTokens: 9},
			`{"source":"resume","session_title":"T","seconds_since_last_response":60,"context_tokens":9}`},
		{Request{Event: SessionStart, Kind: "startup"}, `{"source":"startup"}`},
		{Request{Event: SessionEnd, Kind: "clear"}, `{"reason":"clear"}`},
		{Request{Event: PreCompact, Kind: "auto"}, `{"trigger":"auto","custom_instructions":null}`},
		{Request{Event: PreCompact, Kind: "manual", Instructions: "i"}, `{"trigger":"manual","custom_instructions":"i"}`},
		{Request{Event: StopFailure, Kind: "rate_limit", Error: "429 Too Many Requests", LastMessage: "m"},
			`{"error":"rate_limit","error_details":"429 Too Many Requests","last_assistant_message":"m"}`},
		{Request{Event: Notification, Kind: "idle_prompt", Message: "m"}, `{"notification_type":"idle_prompt","message":"m"}`},
	} {
		w := newWorld(t)
		in := filepath.Join(w.home, "in")
		c.req.SessionID = "ses_1"
		w.ready(hook(c.req.Event, "", command("cat > "+in))).Run(context.Background(), c.req, new(log).emit)
		var got, want map[string]any
		data, _ := os.ReadFile(in)
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("%s: stdin %q: %v", c.req.Event, data, err)
		}
		_ = json.Unmarshal([]byte(c.want), &want)
		if got["session_id"] != "ses_1" || got["hook_event_name"] != c.req.Event {
			t.Errorf("%s: %v", c.req.Event, got)
		}
		for k, v := range want {
			if g, ok := got[k]; !ok || g != v {
				t.Errorf("%s: %s = %v, want %v", c.req.Event, k, g, v)
			}
		}
		if _, ok := want["context_tokens"]; !ok && got["context_tokens"] != nil {
			t.Errorf("%s: context_tokens %v", c.req.Event, got["context_tokens"])
		}
	}
}

// Claude Code's budget for SessionEnd: 1.5 s, the longest timeout in a
// settings file up to a minute, or the environment variable.
func TestSessionEndBudget(t *testing.T) {
	const ms = time.Millisecond
	for _, c := range []struct {
		name, env string
		scopes    []string
		timeouts  []float64
		want      []time.Duration
	}{
		{"default", "", []string{config.ScopeUser}, []float64{0}, []time.Duration{1500 * ms}},
		{"own timeout", "", []string{config.ScopeUser, config.ScopeUser}, []float64{10, 0}, []time.Duration{10 * time.Second, 1500 * ms}},
		{"at most a minute", "", []string{config.ScopeProject}, []float64{600}, []time.Duration{time.Minute}},
		{"a plugin's does not count", "", []string{ScopePlugin}, []float64{30}, []time.Duration{1500 * ms}},
		{"variable", "3000", []string{config.ScopeUser, config.ScopeUser}, []float64{10, 0}, []time.Duration{3 * time.Second, 3 * time.Second}},
		{"short own", "3000", []string{config.ScopeUser}, []float64{1}, []time.Duration{time.Second}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ONLYBASH_SESSIONEND_HOOKS_TIMEOUT_MS", c.env)
			var jobs []job
			for i, s := range c.scopes {
				h := Handler{Event: SessionEnd, TimeoutSec: c.timeouts[i]}
				jobs = append(jobs, job{src: &Source{Scope: s}, h: h, limit: h.timeout()})
			}
			limitSessionEnd(jobs)
			for i, j := range jobs {
				if j.limit != c.want[i] {
					t.Errorf("hook %d: %s, want %s", i, j.limit, c.want[i])
				}
			}
		})
	}
}

// Who approved a file when OnlyBash said "SessionStart is unsupported, does
// not run" did not agree to run it: only the hooks they knew go on.
func TestOldApprovalDoesNotCoverSessionEvents(t *testing.T) {
	w := newWorld(t)
	mark := filepath.Join(w.home, "ran")
	w.write(".onlybash/settings.json", fmt.Sprintf(`{"hooks":{
		"SessionStart":[{"hooks":[{"type":"command","command":"touch %s"}]}],
		"Stop":[{"hooks":[{"type":"command","command":"true"}]}]}}`, mark))
	w.approve(config.ScopeProject)
	// The approval as the version before wrote it.
	store, err := readStore()
	if err != nil {
		t.Fatal(err)
	}
	now := w.source(config.ScopeProject)
	file, err := config.ReadHookSettings(filepath.Join(w.project, ".onlybash", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	canon, err := canonical(file.Hooks)
	if err != nil {
		t.Fatal(err)
	}
	if now.Hash != contentHash(2, now.File, canon) {
		t.Fatal("the test hashes something else than Load")
	}
	store.Approvals[0].Hash = contentHash(1, now.File, canon)
	if err := changeStore(func(s *approvals) { *s = store }); err != nil {
		t.Fatal(err)
	}

	src := w.source(config.ScopeProject)
	if src.Status != StatusApproved || src.PendingHooks() != 1 || !src.Pending() {
		t.Fatalf("status %s, %d wait", src.Status, src.PendingHooks())
	}
	set := Load(w.project, nil)
	if set.Missing() == nil {
		t.Error("--require-hooks would go on without the hook")
	}
	r := NewRunner(set, w.project, nil)
	if r.Matches(SessionStart, "startup", nil) || !r.Matches(Stop, "", nil) {
		t.Error("the known hook must run and the new one not")
	}
	r.Run(context.Background(), Request{Event: SessionStart, Kind: "startup"}, new(log).emit)
	if exists(mark) {
		t.Fatal("a hook ran that nobody approved")
	}
	w.approve(config.ScopeProject)
	NewRunner(Load(w.project, nil), w.project, nil).Run(context.Background(), Request{Event: SessionStart, Kind: "startup"}, new(log).emit)
	if !exists(mark) {
		t.Fatal("approved again, it must run")
	}
}

// A file approved before OnlyBash ran StopFailure keeps its hooks, session
// events too; that one waits.
func TestOldApprovalAndStopFailure(t *testing.T) {
	w := newWorld(t)
	entry := `[{"hooks":[{"type":"command","command":"true"}]}]`
	for _, c := range []struct {
		version      int
		start, waits bool
	}{{1, false, true}, {2, true, true}, {3, true, false}} {
		w.write(".onlybash/settings.json", `{"hooks":{"SessionStart":`+entry+`,"Stop":`+entry+`,"StopFailure":`+entry+`}}`)
		w.approve(config.ScopeProject)
		file, err := config.ReadHookSettings(filepath.Join(w.project, ".onlybash", "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		canon, _ := canonical(file.Hooks)
		if err := changeStore(func(s *approvals) {
			s.Approvals[0].Hash = contentHash(c.version, s.Approvals[0].File, canon)
		}); err != nil {
			t.Fatal(err)
		}
		r := NewRunner(Load(w.project, nil), w.project, nil)
		if !r.Matches(Stop, "", nil) || r.Matches(SessionStart, "startup", nil) != c.start || r.Matches(StopFailure, "unknown", nil) == c.waits {
			t.Errorf("version %d: Stop %v, SessionStart %v, StopFailure %v", c.version, r.Matches(Stop, "", nil), r.Matches(SessionStart, "startup", nil), r.Matches(StopFailure, "unknown", nil))
		}
	}
}
