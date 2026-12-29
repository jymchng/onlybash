package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/shell"
)

func bashRequest(event, cmd string) Request {
	in, _ := json.Marshal(map[string]string{"command": cmd})
	return Request{Event: event, Tool: "bash", ToolCallID: "c1", Input: in, Prompt: "hi", PermissionMode: "manual"}
}

func TestOutcomes(t *testing.T) {
	for _, c := range []struct {
		name, event, script, extra string
		decision                   Decision
		reason, outcome            string
	}{
		{"ok", PreToolUse, "exit 0", "", None, "", "ok"},
		{"exit 2", PreToolUse, "echo no >&2; exit 2", "", Block, "no", "block"},
		{"exit 1", PreToolUse, "exit 1", "", None, "", "error"},
		{"exit 1 closed", PreToolUse, "exit 1", `,"onFailure":"block"`, Block, "code 1", "error"},
		{"exit 1 goes on", PreToolUse, "exit 1", `,"onFailure":"continue"`, None, "", "error"},
		{"exit 2 still blocks", PreToolUse, "echo no >&2; exit 2", `,"onFailure":"continue"`, Block, "no", "block"},
		{"missing program closed", PreToolUse, "/no/such/thing", `,"onFailure":"block"`, Block, "127", "error"},
		{"timeout", PreToolUse, "sleep 5", `,"timeout":0.2`, None, "", "timeout"},
		{"timeout closed", PreToolUse, "sleep 5", `,"timeout":0.2,"onFailure":"block"`, Block, "longer", "timeout"},
		{"bad JSON", PreToolUse, "echo '{oops'", "", None, "", "bad_output"},
		{"bad JSON closed", PreToolUse, "echo '{oops'", `,"onFailure":"block"`, Block, "JSON", "bad_output"},
		{"two objects closed", PreToolUse, "echo '{}{}'", `,"onFailure":"block"`, Block, "JSON", "bad_output"},
		{"unknown verdict closed", PreToolUse, `echo '{"hookSpecificOutput":{"permissionDecision":"no"}}'`, `,"onFailure":"block"`, Block, "", "bad_output"},
		{"other event's output", PreToolUse, `echo '{"hookSpecificOutput":{"hookEventName":"Stop","permissionDecision":"allow"}}'`, "", None, "", "bad_output"},
		{"deny", PreToolUse, `echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"r"}}'`, "", Block, "r", "block"},
		{"ask", PreToolUse, `echo '{"hookSpecificOutput":{"permissionDecision":"ask"}}'`, "", Ask, "", "ask"},
		{"allow", PreToolUse, `echo '{"hookSpecificOutput":{"permissionDecision":"allow"}}'`, "", Allow, "", "allow"},
		{"continue false", PreToolUse, `echo '{"continue":false,"stopReason":"halt"}'`, "", Block, "halt", "block"},
		{"permission allow", PermissionRequest, `echo '{"hookSpecificOutput":{"decision":{"behavior":"allow"}}}'`, "", Allow, "", "allow"},
		{"permission deny", PermissionRequest, `echo '{"hookSpecificOutput":{"decision":{"behavior":"deny","message":"m"}}}'`, "", Block, "m", "block"},
		{"permission exit 1 closed", PermissionRequest, "exit 1", `,"onFailure":"block"`, Block, "", "error"},
		{"post block", PostToolUse, `echo '{"decision":"block","reason":"fix it"}'`, "", Block, "fix it", "block"},
		{"post never fails closed", PostToolUse, "exit 1", `,"onFailure":"block"`, None, "", "error"},
		{"stop", Stop, "echo tests fail >&2; exit 2", "", Block, "tests fail", "block"},
		{"stop never fails closed", Stop, "exit 1", `,"onFailure":"block"`, None, "", "error"},
		{"prompt", UserPromptSubmit, "echo no >&2; exit 2", "", Block, "no", "block"},
		{"prompt exit 3 closed", UserPromptSubmit, "exit 3", `,"onFailure":"block"`, Block, "code 3", "error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			r := w.ready(hook(c.event, "", command(c.script)+c.extra))
			var l log
			out := r.Run(context.Background(), bashRequest(c.event, "ls"), l.emit)
			if out.Decision != c.decision || !strings.Contains(out.Reason, c.reason) {
				t.Errorf("outcome %+v, want %q %q", out, c.decision, c.reason)
			}
			if got := l.outcome(); got != c.outcome {
				t.Errorf("hook.finished outcome %q, want %q", got, c.outcome)
			}
		})
	}
}

func TestInvalidMatcherFailsClosed(t *testing.T) {
	w := newWorld(t)
	r := w.ready(hook(PreToolUse, "(", command("true")+`,"onFailure":"block"`))
	if out := r.Run(context.Background(), bashRequest(PreToolUse, "ls"), new(log).emit); out.Decision != Block {
		t.Fatalf("%+v", out)
	}
	r = w.ready(hook(PreToolUse, "(", command("true")))
	if r.Matches(PreToolUse, "bash", nil) {
		t.Fatal("an invalid hook ran")
	}
}

// Whatever its status, a source that is not approved starts no process.
func TestOnlyApprovedSourcesRun(t *testing.T) {
	w := newWorld(t)
	mark := filepath.Join(w.home, "ran")
	w.write(".onlybash/settings.json", hook(PreToolUse, "", command("touch "+mark)+`,"onFailure":"block"`))
	set := Load(w.project, nil)
	for _, st := range []Status{StatusUnapproved, StatusChanged, StatusDenied, StatusDisabled, StatusNotEnabled, StatusUnreadable, ""} {
		set.Sources[0].Status = st
		if out := NewRunner(set, w.project, nil).Run(context.Background(), bashRequest(PreToolUse, "ls"), new(log).emit); out.Decision != None || exists(mark) {
			t.Fatalf("%q ran: %+v", st, out)
		}
	}
}

func TestScriptChangedDuringRun(t *testing.T) {
	w := newWorld(t)
	mark := filepath.Join(w.home, "ran")
	w.write("check.sh", "exit 0")
	r := w.ready(hook(PreToolUse, "", command("sh ./check.sh")))
	closed := newRunnerWith(w, `,"onFailure":"block"`)
	w.write("check.sh", "touch "+mark)
	var l log
	if out := r.Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit); out.Decision != None {
		t.Fatalf("%+v", out)
	}
	if exists(mark) {
		t.Fatal("the changed script ran")
	}
	if len(l.kinds) != 1 || l.kinds[0] != "hooks.withheld" || l.events[0]["reason"] != "changed" {
		t.Fatalf("events %v %v", l.kinds, l.events)
	}
	if out := closed.Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit); out.Decision != Block || exists(mark) {
		t.Fatalf("a guard that cannot run let the call through: %+v", out)
	}
}

func newRunnerWith(w world, extra string) *Runner {
	return w.ready(hook(PreToolUse, "", command("sh ./check.sh")+extra))
}

func TestHookInputAndEnvironment(t *testing.T) {
	w := newWorld(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
	t.Setenv("ONLYBASH_API_TOKEN", "tok-secret")
	t.Setenv("LC_TIME", "C")
	t.Setenv(sandbox.InCommand, "")
	in, env := filepath.Join(w.home, "in"), filepath.Join(w.home, "env")
	r := w.ready(hook(PreToolUse, "", command(fmt.Sprintf("cat > %s; env > %s; pwd >> %s", in, env, env))))
	req := bashRequest(PreToolUse, "git push")
	req.SessionID, req.TaskID, req.Model = "ses_1", "tsk_1", "m"
	r.Run(context.Background(), req, new(log).emit)
	var doc map[string]any
	data, _ := os.ReadFile(in)
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("stdin %q: %v", data, err)
	}
	for k, want := range map[string]any{"session_id": "ses_1", "prompt_id": "tsk_1", "permission_mode": "default",
		"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_use_id": "c1", "cwd": w.project, "model": "m"} {
		if doc[k] != want {
			t.Errorf("%s = %v, want %v", k, doc[k], want)
		}
	}
	if ti, _ := doc["tool_input"].(map[string]any); ti["command"] != "git push" {
		t.Errorf("tool_input %v", doc["tool_input"])
	}
	got, _ := os.ReadFile(env)
	if strings.Contains(string(got), "secret") {
		t.Errorf("the hook saw a secret:\n%s", got)
	}
	for _, want := range []string{"CLAUDE_PROJECT_DIR=" + w.project, "ONLYBASH_PROJECT_DIR=" + w.project, "HOME=" + w.home, "LC_TIME=C", sandbox.InCommand + "=1"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
}

func TestArgsAreNotReadByAShell(t *testing.T) {
	w := newWorld(t)
	out := filepath.Join(w.home, "out")
	w.write("args.sh", "#!/bin/sh\nprintf '%s|' \"$@\" > "+out+"\n")
	r := w.ready(hook(Stop, "", `"command":"${CLAUDE_PROJECT_DIR}/args.sh","args":["a b","$(touch x)","it's",";"]`))
	r.Run(context.Background(), Request{Event: Stop}, new(log).emit)
	if got, _ := os.ReadFile(out); string(got) != "a b|$(touch x)|it's|;|" {
		t.Fatalf("args %q", got)
	}
}

// On Windows, too, where hooks with args did not run at all.
func TestArgsOfAProgram(t *testing.T) {
	if !shell.IsPosix(shell.Path()) {
		t.Skip("needs the bash of Git for Windows")
	}
	w := anyWorld(t)
	r := w.ready(hook(Stop, "", `"command":"git","args":["config","--file","${CLAUDE_PROJECT_DIR}/out file","a.b","it's \\ $(touch x); & %PATH%"]`))
	seen := new(log)
	r.Run(context.Background(), Request{Event: Stop}, seen.emit)
	got, err := exec.Command("git", "config", "--file", filepath.Join(w.project, "out file"), "a.b").Output()
	if err != nil || strings.TrimSpace(string(got)) != `it's \ $(touch x); & %PATH%` {
		t.Fatalf("%q %v, outcome %q", got, err, seen.outcome())
	}
}

func TestCombine(t *testing.T) {
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	for name, c := range map[string]struct {
		in   []result
		want Outcome
	}{
		"block wins":              {[]result{{decision: Allow}, {decision: Block, reason: "a"}, {decision: Ask}, {decision: Block, reason: "b"}}, Outcome{Decision: Block, Reason: "a\nb"}},
		"ask over allow":          {[]result{{decision: Ask, reason: "q"}, {decision: Allow, reason: "y"}}, Outcome{Decision: Ask, Reason: "q"}},
		"another's allow dropped": {[]result{{decision: Allow}, {input: raw("1")}}, Outcome{Input: raw("1")}},
		"own allow kept":          {[]result{{decision: Allow, input: raw("1")}}, Outcome{Decision: Allow, Input: raw("1")}},
		"last rewrite wins":       {[]result{{decision: Allow, input: raw("1")}, {input: raw("2")}}, Outcome{Input: raw("2")}},
	} {
		got := combine(c.in)
		if got.Decision != c.want.Decision || got.Reason != c.want.Reason || string(got.Input) != string(c.want.Input) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestIdenticalHooksRunOnceAndCancelStopsThem(t *testing.T) {
	w := newWorld(t)
	count := filepath.Join(w.home, "count")
	h := `{"type":"command",` + command("echo x >> "+count+"; exec sleep 30") + `}`
	r := w.ready(`{"hooks":{"PreToolUse":[{"hooks":[` + h + `,` + h + `]},{"matcher":"Bash","hooks":[` + h + `]}]}}`)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Outcome, 1)
	go func() { done <- r.Run(ctx, bashRequest(PreToolUse, "ls"), new(log).emit) }()
	for i := 0; !exists(count) && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case out := <-done:
		if out.Decision != Block {
			t.Fatalf("a cancelled guard let the call through: %+v", out)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelling did not stop the hook")
	}
	if got, _ := os.ReadFile(count); string(got) != "x\n" {
		t.Fatalf("ran %q", got)
	}
}

func TestPromptContextAndSystemMessage(t *testing.T) {
	w := newWorld(t)
	r := w.ready(hook(UserPromptSubmit, "", command("echo branch: main")))
	if out := r.Run(context.Background(), Request{Event: UserPromptSubmit, Prompt: "p"}, new(log).emit); len(out.Context) != 1 || out.Context[0] != "branch: main" {
		t.Fatalf("%+v", out)
	}
	r = w.ready(hook(PostToolUse, "", command(`echo '{"systemMessage":"hey","suppressOutput":true}'`)))
	var l log
	r.Run(context.Background(), bashRequest(PostToolUse, "ls"), l.emit)
	last := l.events[len(l.events)-1]
	if last["message"] != "hey" || fmt.Sprint(last["ignored_fields"]) != "[suppressOutput]" {
		t.Fatalf("%v", last)
	}
}
