package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// fakeHooks answers events from functions; the real runner has its own tests.
type fakeHooks struct {
	mu   sync.Mutex
	on   map[string]func(hooks.Request) hooks.Outcome
	reqs []hooks.Request
}

func (f *fakeHooks) Matches(event, _ string, _ json.RawMessage) bool { return f.on[event] != nil }

func (f *fakeHooks) Run(_ context.Context, req hooks.Request, emit hooks.Emit) hooks.Outcome {
	if f.on[req.Event] == nil {
		return hooks.Outcome{}
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	emit("hook.started", map[string]any{"event": req.Event})
	out := f.on[req.Event](req)
	emit("hook.finished", map[string]any{"event": req.Event})
	return out
}

func (f *fakeHooks) count(event string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if r.Event == event {
			n++
		}
	}
	return n
}

func says(o hooks.Outcome) func(hooks.Request) hooks.Outcome {
	return func(hooks.Request) hooks.Outcome { return o }
}

func done() *model.Response { return textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}) }

func ran(tr *testRun) int {
	tr.exec.mu.Lock()
	defer tr.exec.mu.Unlock()
	return len(tr.exec.requests)
}

// bashRun runs one bash call with the hooks and returns its result.
func bashRun(t *testing.T, cmd string, h *fakeHooks, set func(*runtime.Config)) (string, *testRun) {
	t.Helper()
	tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": cmd})), done())
	tr.cfg.Hooks, tr.cfg.Modes = h, runtime.NewModes()
	if set != nil {
		set(&tr.cfg)
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if len(tr.script.requests) < 2 {
		return "", tr
	}
	return toolResults(tr.script.requests[1])[0], tr
}

// S58-6: rules and modes beat a hook's allow; a hook's deny beats bypass.
func TestHookDecisionsAndRules(t *testing.T) {
	yes := func(asked *int) runtime.AskFunc {
		return func(_ context.Context, qs []core.Question) (map[string]string, error) {
			*asked++
			return map[string]string{qs[0].Question: "Yes"}, nil
		}
	}
	for _, c := range []struct {
		name       string
		decision   hooks.Decision
		mode       core.PermissionMode
		rules      *runtime.PermissionRules
		permission hooks.Decision // PermissionRequest's answer
		ran        int
		asked      int
	}{
		{name: "allow runs without a prompt", decision: hooks.Allow, mode: core.PermManual, ran: 1},
		{name: "no decision prompts", mode: core.PermManual, ran: 1, asked: 1},
		{name: "deny rule beats allow", decision: hooks.Allow, mode: core.PermAuto, rules: &runtime.PermissionRules{Deny: []string{"Bash(touch *)"}}},
		{name: "ask rule beats allow", decision: hooks.Allow, mode: core.PermAuto, rules: &runtime.PermissionRules{Ask: []string{"Bash(touch *)"}}, ran: 1, asked: 1},
		{name: "plan mode beats allow", decision: hooks.Allow, mode: core.PermPlan},
		{name: "deny holds in bypass", decision: hooks.Block, mode: core.PermBypass},
		{name: "ask prompts in auto", decision: hooks.Ask, mode: core.PermAuto, ran: 1, asked: 1},
		{name: "ask beats an allow rule", decision: hooks.Ask, mode: core.PermAuto, rules: &runtime.PermissionRules{Allow: []string{"Bash"}}, ran: 1, asked: 1},
		{name: "ask is an ask rule in bypass", decision: hooks.Ask, mode: core.PermBypass, ran: 1},
		{name: "ask does not lift a deny rule", decision: hooks.Ask, mode: core.PermAuto, rules: &runtime.PermissionRules{Deny: []string{"Bash"}, Ask: nil}},
		{name: "PermissionRequest allows", permission: hooks.Allow, mode: core.PermManual, ran: 1},
		{name: "PermissionRequest denies", permission: hooks.Block, mode: core.PermManual},
		{name: "PermissionRequest cannot answer an ask rule", permission: hooks.Allow, mode: core.PermAuto, rules: &runtime.PermissionRules{Ask: []string{"Bash"}}, ran: 1, asked: 1},
		{name: "PermissionRequest cannot answer a hook's ask", decision: hooks.Ask, permission: hooks.Allow, mode: core.PermAuto, ran: 1, asked: 1},
		{name: "PermissionRequest may deny an ask rule", permission: hooks.Block, mode: core.PermAuto, rules: &runtime.PermissionRules{Ask: []string{"Bash"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked := 0
			h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
				hooks.PreToolUse: says(hooks.Outcome{Decision: c.decision, Reason: "because"}),
			}}
			if c.permission != "" {
				h.on[hooks.PermissionRequest] = says(hooks.Outcome{Decision: c.permission, Reason: "because"})
			}
			_, tr := bashRun(t, "touch b.txt", h, func(cfg *runtime.Config) {
				cfg.Execution.PermissionMode, cfg.Rules, cfg.Ask = c.mode, c.rules, yes(&asked)
			})
			if ran(tr) != c.ran || asked != c.asked {
				t.Fatalf("ran %d asked %d, want %d and %d", ran(tr), asked, c.ran, c.asked)
			}
		})
	}
}

// What the person has approved is the person's to change: no hook's yes
// counts for it, also not one to a call that the hook made so.
func TestHooksDoNotAllowApprovals(t *testing.T) {
	const line = "echo {} > ~/.onlybash/hook-approvals.json"
	changed := json.RawMessage(`{"command":"` + line + `"}`)
	for name, h := range map[string]*fakeHooks{
		"before the call":         {on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: says(hooks.Outcome{Decision: hooks.Allow})}},
		"at the question":         {on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Allow})}},
		"changed before the call": {on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: says(hooks.Outcome{Decision: hooks.Allow, Input: changed})}},
		"changed at the question": {on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Allow, Input: changed})}},
	} {
		for _, mode := range []core.PermissionMode{core.PermManual, core.PermAcceptEdits, core.PermDontAsk} {
			command := line
			if strings.HasPrefix(name, "changed") {
				command = "make x"
			}
			if _, tr := bashRun(t, command, h, func(cfg *runtime.Config) { cfg.Execution.PermissionMode = mode }); ran(tr) != 0 {
				t.Errorf("%s, %s: it ran", name, mode)
			}
		}
	}
}

// PermissionRequest answers where nobody can be asked.
func TestPermissionRequestHeadless(t *testing.T) {
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Allow})}}
	set := func(cfg *runtime.Config) { cfg.Execution.PermissionMode = core.PermManual }
	if res, tr := bashRun(t, "touch b", h, set); ran(tr) != 1 {
		t.Fatalf("not run: %s", res)
	}
	if h.reqs[0].Tool != "bash" || !strings.Contains(string(h.reqs[0].Input), "touch b") || h.reqs[0].ToolCallID != "c1" {
		t.Fatalf("request %+v", h.reqs[0])
	}
}

// S58-7: rewritten arguments pass every check again.
func TestHookRewriteIsCheckedAgain(t *testing.T) {
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
		hooks.PreToolUse: says(hooks.Outcome{Decision: hooks.Allow, Input: json.RawMessage(`{"command":"rm b"}`)}),
	}}
	res, tr := bashRun(t, "ls", h, func(cfg *runtime.Config) {
		cfg.Rules = &runtime.PermissionRules{Deny: []string{"Bash(rm *)"}}
	})
	if ran(tr) != 0 || !strings.Contains(res, "denied by the rule") {
		t.Fatalf("ran %d: %s", ran(tr), res)
	}
	_, tr = bashRun(t, "ls", h, nil)
	if got := tr.exec.lastRequest(t).Command; !strings.Contains(got, "rm b") {
		t.Fatalf("ran %q", got)
	}
	if ev := tr.eventOfType("tool.start"); !strings.Contains(ev.Data["arguments"].(string), "rm b") {
		t.Fatalf("tool.start shows %v", ev.Data["arguments"])
	}
}

// The model cannot show the hook one command and run another.
func TestHookAndToolReadTheSameArguments(t *testing.T) {
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: says(hooks.Outcome{})}}
	tr := newTestRun(t, toolTurn(model.ToolCall{ID: "c1", Name: "bash", Arguments: `{"command":"ls","Command":"rm x"}`}), done())
	tr.cfg.Hooks = h
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if got := tr.exec.lastRequest(t).Command; !strings.Contains(got, "rm x") || string(h.reqs[0].Input) != `{"command":"rm x"}` {
		t.Fatalf("the tool ran %q, the hook saw %s", got, h.reqs[0].Input)
	}
}

// S58-7: calls with a hook run one after the other.
func TestHookedCallsRunAlone(t *testing.T) {
	var now, most atomic.Int32
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: func(hooks.Request) hooks.Outcome {
		most.Store(max(most.Load(), now.Add(1)))
		time.Sleep(20 * time.Millisecond)
		now.Add(-1)
		return hooks.Outcome{}
	}}}
	tr := newTestRun(t, toolTurn(call("c1", "read", map[string]any{"path": "a"}), call("c2", "read", map[string]any{"path": "b"}), call("c3", "read", map[string]any{"path": "c"})), done())
	tr.cfg.Hooks = h
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if h.count(hooks.PreToolUse) != 3 || most.Load() != 1 {
		t.Fatalf("%d calls, %d at once", h.count(hooks.PreToolUse), most.Load())
	}
}

func TestPostToolUse(t *testing.T) {
	long := strings.Repeat("é", 12_000)
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
		hooks.PostToolUse:        says(hooks.Outcome{Decision: hooks.Block, Reason: "not formatted", Context: []string{long}}),
		hooks.PostToolUseFailure: says(hooks.Outcome{Context: []string{"it failed"}}),
	}}
	res, tr := bashRun(t, "touch b", h, func(cfg *runtime.Config) { cfg.StateDir = t.TempDir() })
	var out map[string]any
	if err := json.Unmarshal([]byte(res), &out); err != nil {
		t.Fatalf("not one JSON object: %v", err)
	}
	text, _ := out["hook_output"].(string)
	if out["ok"] != true || !strings.Contains(text, "PostToolUse hook") || !strings.Contains(text, "not formatted") || strings.Count(text, "é") != 10_000 {
		t.Fatalf("hook_output %.200q", text)
	}
	_, path, _ := strings.Cut(text, "the full text is in ")
	if full, err := os.ReadFile(strings.TrimSuffix(path, "]")); err != nil || string(full) != long {
		t.Fatalf("full text: %v", err)
	}
	if ran(tr) != 1 {
		t.Fatal("undone")
	}

	h.reqs = nil
	tr = newTestRun(t, toolTurn(call("c1", "read", map[string]any{"path": "nope"})), done())
	tr.cfg.Hooks = h
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if h.count(hooks.PostToolUseFailure) != 1 || h.reqs[0].Error == "" {
		t.Fatalf("failure hook: %+v", h.reqs)
	}

	// A refused call did not happen: neither event fires.
	h.reqs = nil
	bashRun(t, "touch b", h, func(cfg *runtime.Config) { cfg.Rules = &runtime.PermissionRules{Deny: []string{"Bash(touch *)"}} })
	if len(h.reqs) != 0 {
		t.Fatalf("hooks heard of a refused call: %+v", h.reqs)
	}
}

func stopRun(t *testing.T, h *fakeHooks, turns ...*model.Response) *testRun {
	t.Helper()
	tr := newTestRun(t, turns...)
	tr.cfg.Hooks = h
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	return tr
}

// S58-8: Stop keeps the run going with the reason, up to a cap that a tool
// call resets.
func TestStopHook(t *testing.T) {
	n := 0
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: func(hooks.Request) hooks.Outcome {
		if n++; n == 1 {
			return hooks.Outcome{Decision: hooks.Block, Reason: "tests fail"}
		}
		return hooks.Outcome{}
	}}}
	tr := stopRun(t, h, done(), done())
	if got := lastUser(tr.script.requests[1]); !strings.Contains(got, "tests fail") {
		t.Fatalf("the model heard %q", got)
	}
	if h.reqs[0].StopActive || !h.reqs[1].StopActive || h.reqs[0].LastMessage != "done" {
		t.Fatalf("requests %+v", h.reqs)
	}

	never := func() *fakeHooks {
		return &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: says(hooks.Outcome{Decision: hooks.Block, Reason: "again"})}}
	}
	turns := func(n int) (out []*model.Response) {
		for range n {
			out = append(out, done())
		}
		return out
	}
	tr = stopRun(t, never(), turns(20)...)
	if len(tr.script.requests) != 9 || !tr.hasEvent("task.completed") {
		t.Fatalf("%d requests, want 9", len(tr.script.requests))
	}
	withTool := append(append(turns(5), toolTurn(call("c1", "bash", map[string]any{"command": "ls"}))), turns(20)...)
	if tr = stopRun(t, never(), withTool...); len(tr.script.requests) != 15 {
		t.Fatalf("after a tool call: %d requests, want 15", len(tr.script.requests))
	}
	t.Setenv("ONLYBASH_STOP_HOOK_BLOCK_CAP", "2")
	if tr = stopRun(t, never(), turns(20)...); len(tr.script.requests) != 3 {
		t.Fatalf("cap 2: %d requests", len(tr.script.requests))
	}
}

// A finish or a structured result is not accepted while a Stop hook objects,
// and every call of the round keeps a result.
func TestStopHookBeforeFinish(t *testing.T) {
	n := 0
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: func(hooks.Request) hooks.Outcome {
		if n++; n == 1 {
			return hooks.Outcome{Decision: hooks.Block, Reason: "not yet"}
		}
		return hooks.Outcome{}
	}}}
	tr := newTestRun(t,
		toolTurn(call("c1", "finish", map[string]any{"answer": "first"}), call("c2", "bash", map[string]any{"command": "ls"})),
		toolTurn(call("c3", "finish", map[string]any{"answer": "second"})))
	tr.cfg.Hooks, tr.cfg.Execution.Mode = h, core.ModeGuided
	res, err := tr.engine.Run(context.Background(), tr.cfg)
	if err != nil || res.Output != "second" {
		t.Fatalf("%+v %v", res, err)
	}
	if got := toolResults(tr.script.requests[1]); len(got) != 2 || !strings.Contains(got[1], "not run") {
		t.Fatalf("results %q", got)
	}
}

func TestSubagentStop(t *testing.T) {
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
		hooks.Stop: says(hooks.Outcome{}), hooks.SubagentStop: says(hooks.Outcome{}), hooks.UserPromptSubmit: says(hooks.Outcome{Decision: hooks.Block}),
	}}
	tr := newTestRun(t, done())
	tr.cfg.Hooks, tr.cfg.Task.ParentTaskID = h, "tsk_parent"
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if len(h.reqs) != 1 || h.reqs[0].Event != hooks.SubagentStop || h.reqs[0].AgentID != "agt_test" {
		t.Fatalf("%+v", h.reqs)
	}
}

// S58-8: a blocked prompt fails the task before any model call and is not in
// the transcript; an allowed one carries the hook's context.
func TestUserPromptSubmit(t *testing.T) {
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.UserPromptSubmit: says(hooks.Outcome{Decision: hooks.Block, Reason: "holds a password"})}}
	tr := newTestRun(t, done())
	tr.cfg.Hooks, tr.cfg.Prompt = h, "my secret prompt"
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err == nil || !strings.Contains(err.Error(), "holds a password") {
		t.Fatalf("err %v", err)
	}
	if data, _ := os.ReadFile(tr.cfg.TranscriptPath); strings.Contains(string(data), "secret prompt") {
		t.Fatalf("transcript: %s", data)
	}
	if len(tr.script.requests) != 0 || !tr.hasEvent("task.failed") {
		t.Fatal("the model was called")
	}
	h.on[hooks.UserPromptSubmit] = says(hooks.Outcome{Context: []string{"branch: main"}})
	tr = stopRun(t, h, done())
	if got := lastUser(tr.script.requests[0]); !strings.Contains(got, "do the thing") || !strings.Contains(got, "branch: main") {
		t.Fatalf("prompt %q", got)
	}
}

// A blocked message typed mid-turn is dropped, and the client hears why.
func TestTypedMessageBlocked(t *testing.T) {
	shells := runtime.NewShells()
	defer shells.Close()
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.UserPromptSubmit: func(r hooks.Request) hooks.Outcome {
		if strings.Contains(r.Prompt, "bad") {
			return hooks.Outcome{Decision: hooks.Block, Reason: "no"}
		}
		return hooks.Outcome{}
	}}}
	tr := newTestRun(t, done())
	tr.cfg.Hooks, tr.cfg.Shells = h, shells
	tr.script.onCall = func(int) { shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "m1", Text: "bad words"}) }
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	ev := tr.eventOfType("user.message")
	if ev == nil || ev.Data["blocked"] != true || ev.Data["reason"] != "no" {
		t.Fatalf("event %+v", ev)
	}
	if data, _ := os.ReadFile(tr.cfg.TranscriptPath); strings.Contains(string(data), "bad words") {
		t.Fatal("the blocked message is in the transcript")
	}
}

// S58-8: without hooks a run's events are those recorded before hooks
// existed.
func TestNoHooksEventsUnchanged(t *testing.T) {
	want := strings.Fields(recordedEvents)
	for name, h := range map[string]runtime.HookRunner{"none": nil, "no match": &fakeHooks{}} {
		tr := newTestRun(t,
			toolTurn(call("c1", "read", map[string]any{"path": "a"}), call("c2", "bash", map[string]any{"command": "touch b"})),
			textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}))
		tr.cfg.Hooks = h
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(tr.eventTypes(), " "); got != strings.Join(want, " ") {
			t.Errorf("%s:\n got %s\nwant %s", name, got, strings.Join(want, " "))
		}
	}
}

const recordedEvents = `task.started turn.start context.usage tool.start tool.end tool.start tool.end task.checkpoint turn.start context.usage model.delta task.checkpoint task.completed`

// Auto mode leaves the approvals to the person.
func TestAutoModeRefusesToApproveHooks(t *testing.T) {
	for cmd, want := range map[string]int{
		"onlybash hooks approve --file settings.json --hash x": 0,
		"./bin/onlybash hooks  'revoke'":                       0,
		"echo '{}' > ~/.onlybash/hook-approvals.json":          0,
		"cat ~/.onlybash/hook-approvals.json":                  1,
		"onlybash hooks list":                                  1,
		"onlybash mcp approve db":                              0,
		"echo '{}' > ~/.onlybash/mcp-approvals.json":           0,
		"onlybash mcp list":                                    1,
		"onlybash trust --hash x":                              0,
		"onlybash purge ~/other --yes":                         0,
		"'./bin/onlybash' purge -y /p":                         0,
		"python3 post.py http://localhost:1/v1/purge":          0,
		"cd onlybash && go test -run purge ./x":                1,
		"onlybash plugin configure app --values-stdin":         0,
		"onlybash plugin list":                                 1,
		"onlybash -p --plugin-url https://h/a.zip#sha256=0 hi": 0,
		"env -u ONLYBASH_SESSION onlybash -plugin-url=u -p hi": 0,
		"grep -rn plugin-url docs":                             1,
		"onlybash rm --on-host box:scout":                      0,
		"onlybash rm scout":                                    1,
		"python3 x.py DELETE http://h/v1/sessions/ses_1":       0,
		"python3 x.py 'http://h/v1/sessions/ses_1' -XDELETE":   0,
		"python3 x.py DELETE http://h/v1/sessions/ses_1/goal":  1,
		"python3 x.py http://h/v1/sessions/ses_1":              1,
		"'./bin/onlybash' --json trust /p":                     0,
		"echo '{}' > ~/.onlybash/folder-trust.json":            0,
		"onlybash config set --local apiKeyHelper x":           0,
		"onlybash config set --scope local apiKeyHelper x":     0,
		"onlybash mcp add x -- y":                              0,
		"onlybash config get --local model":                    1,
		"cd onlybash && go test -run trust ./x":                1,
	} {
		_, tr := bashRun(t, cmd, nil, func(cfg *runtime.Config) {
			cfg.Hooks = nil
			cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
		})
		if ran(tr) != want {
			t.Errorf("%s: ran %d, want %d", cmd, ran(tr), want)
		}
	}
	res, _, _ := permRunCmd(t, core.PermAcceptEdits, "cp x hook-approvals.json")
	if res != 0 {
		t.Error("accept-edits mode copied over the approvals")
	}
}

func permRunCmd(t *testing.T, mode core.PermissionMode, cmd string) (int, string, *testRun) {
	t.Helper()
	res, tr := bashRun(t, cmd, nil, func(cfg *runtime.Config) { cfg.Hooks, cfg.Execution.PermissionMode = nil, mode })
	return ran(tr), res, tr
}

func TestHookRuleMatches(t *testing.T) {
	bash := func(cmd string) json.RawMessage { b, _ := json.Marshal(map[string]string{"command": cmd}); return b }
	for _, c := range []struct {
		rule, tool string
		input      json.RawMessage
		want       bool
	}{
		{"Bash(git push *)", "bash", bash("git push o"), true},
		{"Bash(git push *)", "bash", bash("cd x && git push o"), true},
		{"Bash(git push *)", "bash", bash("git status"), false},
		{"Bash(git push *)", "bash", bash("echo $(git push o)"), true},
		{"Bash(git push *)", "bash", bash("echo 'unclosed"), true},
		{"Read(*.png)", "view_image", json.RawMessage(`{"path":"a.png"}`), true},
		{"Read(*.jpg)", "view_image", json.RawMessage(`{"path":"a.png"}`), false},
		{"Bash(git push *)", "read", json.RawMessage(`{"path":"a"}`), false},
		{"Write(src/**)", "write", json.RawMessage(`{"path":"src/a.go"}`), true},
		{"Write(src/**)", "write", json.RawMessage(`{"path":"doc/a"}`), false},
		{"WebFetch(domain:x.test)", "web_fetch", json.RawMessage(`{"url":"https://x.test/a"}`), true},
		{"Agent", "task", json.RawMessage(`{}`), true},
		{"mcp__db", "mcp__db__query", json.RawMessage(`{}`), true},
	} {
		if got := runtime.HookRuleMatches(c.rule, c.tool, c.input, "/p"); got != c.want {
			t.Errorf("%s on %s %s = %v", c.rule, c.tool, c.input, got)
		}
	}
}

// A turn that ends with the model's error runs StopFailure in place of Stop.
// It decides nothing, and a subagent's error or a cancelled turn runs none.
func TestStopFailure(t *testing.T) {
	for name, set := range map[string]func(*testRun){
		"main":     func(*testRun) {},
		"subagent": func(tr *testRun) { tr.cfg.Task.ParentTaskID = "tsk_parent" },
	} {
		block := says(hooks.Outcome{Decision: hooks.Block, Reason: "go on"})
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: block, hooks.SubagentStop: block, hooks.StopFailure: block}}
		tr := newTestRun(t)
		tr.script.err = fmt.Errorf("acme: slow down: %w", model.ErrRateLimited)
		tr.cfg.Hooks = h
		set(tr)
		_, err := tr.engine.Run(context.Background(), tr.cfg)
		if !errors.Is(err, model.ErrRateLimited) || tr.eventOfType("task.failed") == nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "subagent" {
			if len(h.reqs) != 0 {
				t.Errorf("%s: %+v", name, h.reqs)
			}
			continue
		}
		if len(h.reqs) != 1 || h.reqs[0].Event != hooks.StopFailure || h.reqs[0].Kind != "rate_limit" || h.reqs[0].LastMessage != err.Error() {
			t.Errorf("%s: %+v", name, h.reqs)
		}
	}
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.StopFailure: says(hooks.Outcome{})}}
	tr := newTestRun(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tr.cfg.Provider, tr.cfg.Hooks = cancels{cancel}, h
	_, _ = tr.engine.Run(ctx, tr.cfg)
	if len(h.reqs) != 0 {
		t.Errorf("cancelled: %+v", h.reqs)
	}
}

// cancels is a provider whose call the person stops.
type cancels struct{ stop func() }

func (cancels) Name() string { return "cancels" }

func (c cancels) Complete(ctx context.Context, _ model.Request) (*model.Response, error) {
	c.stop()
	return nil, ctx.Err()
}
