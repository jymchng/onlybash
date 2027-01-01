package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
)

// printHarness is a daemon with one conversation, and the ways in which turns
// that nobody typed start there.
type printHarness struct {
	*wakeHarness
	sid string
}

// turn is a turn of a client that is over: of a window, or of `onlybash -p`.
func (p *printHarness) turn(print bool, mode core.PermissionMode, flags map[string]string) *core.Task {
	p.t.Helper()
	md := map[string]string{InteractiveKey: "true", ProjectDirKey: p.t.TempDir()}
	if print {
		md = map[string]string{"await_background_agents": "true", ProjectDirKey: md[ProjectDirKey], NoApprovalQueueKey: "true"}
	}
	for k, v := range flags {
		md[k] = v
	}
	now := core.Now()
	k := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: p.agent.ID, SessionID: p.sid, State: core.TaskCompleted, Input: "x",
		Execution: core.ExecutionConfig{PermissionMode: mode}, Metadata: md, CreatedAt: now, FinishedAt: &now, Version: 1}
	if err := p.srv.Store.CreateTask(context.Background(), k); err != nil {
		p.t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // the order is that of the clock
	return k
}

func (p *printHarness) newest() *core.Task { all := p.tasks(p.sid); return all[len(all)-1] }

func (p *printHarness) ask(method, path string, body any) map[string]any {
	p.t.Helper()
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	p.h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(string(b))))
	if rec.Code >= http.StatusBadRequest {
		p.t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

// by starts a turn in one of the ways and returns it when it is over.
func (p *printHarness) by(way, text string) *core.Task {
	p.t.Helper()
	before := p.newest().ID
	switch way {
	case "message":
		if r := (&controlSockets{srv: p.srv}).send(context.Background(), p.sid, ctlsock.Request{Op: "send", Message: text}); !r.OK {
			p.t.Fatal(r.Error)
		}
	case "schedule":
		id := p.schedule(core.ScheduleRequest{Name: "s", Prompt: text, EverySeconds: 86400, SessionID: p.sid})
		p.ask("POST", "/v1/schedules/"+id+"/run", map[string]any{})
	case "goal":
		run, err := workflowService{p.srv}.Start(context.Background(), p.sid, api.StartWorkflowRequest{Workflow: "goal_flow", Intent: text, Goals: []api.GoalInput{{Text: text}}, SkipClarify: true})
		if err != nil {
			p.t.Fatal(err)
		}
		defer func() { _, _ = p.srv.workflows.Cancel(context.Background(), run.ID); p.quiet(p.sid) }()
	}
	eventually(p.t, "a new turn", func() bool { return p.newest().ID != before })
	k := waitTask(p.t, p.srv, p.newest().ID)
	if way != "goal" {
		p.quiet(p.sid)
	}
	return k
}

func newPrintHarness(t *testing.T, background bool, fn func(context.Context, model.Request) (*model.Response, error)) *printHarness {
	t.Helper()
	p := &printHarness{wakeHarness: newWakeHarness(t, fn), sid: core.NewID(core.PrefixSession)}
	p.srv.schedules.start()
	s := &core.Session{ID: p.sid, AgentID: p.agent.ID, Status: core.SessionRunning, MachineID: "machine-test", Workspace: t.TempDir(), CreatedAt: core.Now(), UpdatedAt: core.Now(), Version: 1}
	s.SetBackground(background)
	if err := p.srv.Store.CreateSession(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return p
}

// What a run of `onlybash -p` allows itself holds for that run. Turns after it
// that nobody typed have what the conversation keeps, and what the run forbade
// may stay forbidden.
func TestWhatAPrintRunAllowsIsItsOwn(t *testing.T) {
	const mark = "MARK"
	for name, flags := range map[string]map[string]string{
		"settings allow":                  {"settings": `{"permissions":{"allow":["Bash(MARK *)"]}}`},
		"settings directories":            {"settings": `{"permissions":{"additionalDirectories":["/MARK"]}}`},
		"settings mode":                   {"settings": `{"permissions":{"defaultMode":"acceptEdits"},"env":{"X":"MARK"}}`},
		"settings hooks":                  {"settings": `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"true MARK"}]}]}}`},
		"settings env":                    {"settings": `{"env":{"PROBE":"MARK"}}`},
		"settings sandbox autoAllow":      {"settings": `{"sandbox":{"mode":"workspace-write","autoAllow":true,"excludedCommands":["MARK *"]}}`},
		"settings autoMode":               {"settings": `{"autoMode":{"allow":["MARK"]}}`},
		"--mcp-config":                    {"mcp_config": `{"MARK":{"command":"true"}}`},
		"--strict-mcp-config":             {"mcp_config": `{"MARK":{"command":"true"}}`, "strict_mcp_config": "true"},
		"--agents":                        {"agents": `{"MARK":{"description":"x","prompt":"y","permissionMode":"bypassPermissions"}}`},
		"--allowedTools":                  {"allowed_tools": "Bash(MARK *)"},
		"--add-dir":                       {"add_dirs": "/MARK"},
		"--plugin-dir":                    {"plugin_dirs": "/MARK"},
		"--append-system-prompt":          {"append_system_prompt": mark},
		"--append-subagent-system-prompt": {"append_subagent_system_prompt": mark},
	} {
		for kind, background := range map[string]bool{"background": true, "terminal": false} {
			t.Run(name+" "+kind, func(t *testing.T) {
				carries := func(k *core.Task) string {
					for key, v := range k.Metadata {
						if strings.Contains(v, mark) || strings.Contains(v, `"autoAllow":true`) {
							return key + " " + v
						}
					}
					return ""
				}
				p := newPrintHarness(t, background, okProvider)
				kept := `{"permissions":{"allow":["Bash(kept *)"],"deny":["Bash(rm *)"]}}`
				p.turn(false, core.PermManual, map[string]string{"settings": kept, "disallowed_tools": "WebFetch"})
				given := map[string]string{"disallowed_tools": "WebSearch", "tools": "Bash,Read"}
				for k, v := range flags {
					given[k] = v
				}
				p.turn(true, core.PermManual, given)
				for i, way := range []string{"message", "message", "schedule", "message", "goal", "schedule"} {
					k := p.by(way, "go on")
					if got := carries(k); got != "" {
						t.Errorf("%d, a %s: it has %s", i, way, got)
					}
					md := k.Metadata
					if !strings.Contains(md["settings"], "Bash(kept *)") || !strings.Contains(md["settings"], "Bash(rm *)") || !strings.Contains(md["disallowed_tools"], "WebFetch") {
						t.Errorf("%d, a %s: what the conversation keeps: %q %q", i, way, md["settings"], md["disallowed_tools"])
					}
					if !strings.Contains(md["disallowed_tools"], "WebSearch") || md["tools"] != "Bash,Read" {
						t.Errorf("%d, a %s: what the run forbade: %q %q", i, way, md["disallowed_tools"], md["tools"])
					}
				}
				// The person's own prompt in the window is for the conversation.
				p.turn(false, core.PermManual, flags)
				if k := p.by("schedule", "go on"); flags["append_system_prompt"]+flags["append_subagent_system_prompt"] == "" && carries(k) == "" {
					t.Errorf("control: a prompt in the window does not count: %v", k.Metadata)
				}
			})
		}
	}
}

// The same with a command that runs or not: by the rule, and by the mode.
func TestAPrintRunLoosensOnlyItself(t *testing.T) {
	for name, flags := range map[string]map[string]string{"rule": {"settings": `{"permissions":{"allow":["Bash(touch *)"]}}`}, "mode": {}} {
		for kind, background := range map[string]bool{"background": true, "terminal": false} {
			t.Run(name+" "+kind, func(t *testing.T) {
				dir := t.TempDir()
				p := newPrintHarness(t, background, func(_ context.Context, req model.Request) (*model.Response, error) {
					last := lastMessage(req)
					if i := strings.Index(last, "MAKE-"); i >= 0 {
						return bashCall("c", "touch "+filepath.Join(dir, last[i+5:i+6]), nil), nil
					}
					return say("ok")
				})
				made := func(n string) bool { _, err := os.Stat(filepath.Join(dir, n)); return err == nil }
				post := func(n string, mode core.PermissionMode, md map[string]string) {
					t.Helper()
					md["project_dir"] = dir
					out := p.ask("POST", "/v1/agents/"+p.agent.ID+"/tasks", map[string]any{"input": "MAKE-" + n, "session_id": p.sid, "metadata": md, "execution": map[string]any{"permission_mode": mode}})
					waitTask(t, p.srv, out["task_id"].(string))
					p.quiet(p.sid)
				}
				own := func() core.PermissionMode {
					m, _ := p.ask("GET", "/v1/sessions/"+p.sid, nil)["permission_mode"].(string)
					return core.PermissionMode(m)
				}
				window := func() map[string]string {
					return map[string]string{InteractiveKey: "true", NoApprovalQueueKey: "true", "prompt_user": "false"}
				}
				run := map[string]string{"await_background_agents": "true", NoApprovalQueueKey: "true"}
				for k, v := range flags {
					run[k] = v
				}
				mode := core.PermManual
				if name == "mode" {
					mode = core.PermBypass
				}
				md := window()
				md[InteractiveKey] = "true"
				p.turn(false, core.PermManual, md)
				if err := p.srv.modes.Set(p.sid, core.PermManual); err != nil {
					t.Fatal(err)
				}
				post("a", mode, run)
				if !made("a") {
					t.Fatal("the run itself may not")
				}
				if got := own(); got != core.PermManual {
					t.Errorf("the conversation's mode after the run: %s", got)
				}
				for i, way := range []string{"message", "schedule", "message"} { // nobody is asked there
					n := string(rune('b' + i))
					if k := p.by(way, "MAKE-"+n); made(n) || len(p.tasks(p.sid)) < 3 {
						t.Errorf("a %s ran it: %v", way, k.Execution)
					}
				}
				s, err := p.srv.Store.GetSession(context.Background(), p.sid)
				if err != nil || s.PermissionMode != core.PermManual {
					t.Errorf("stored: %v %v", s, err)
				}
			})
		}
	}
}

// A subagent of such a run that is written to later, and what the person or the
// browser starts with the flags of the newest turn.
func TestWhatComesFromAPrintRunLater(t *testing.T) {
	p := newPrintHarness(t, false, okProvider)
	ctx := context.Background()
	allow := map[string]string{"settings": `{"permissions":{"allow":["Bash(MARK *)"],"deny":["Bash(rm *)"]}}`, "mcp_config": `{"MARK":{"command":"true"}}`, "allowed_tools": "MARK"}
	p.turn(false, core.PermManual, map[string]string{"disallowed_tools": "WebFetch"})
	run := p.turn(true, core.PermBypass, allow)
	clean := func(what string, md map[string]string) {
		t.Helper()
		for k, v := range md {
			if strings.Contains(v, "MARK") {
				t.Errorf("%s: %s %s", what, k, v)
			}
		}
		if !strings.Contains(md["settings"], "Bash(rm *)") || md["disallowed_tools"] != "WebFetch" {
			t.Errorf("%s: what was forbidden: %v", what, md)
		}
	}
	_, _, md, ok := BrowserTurn(p.tasks(p.sid))
	if clean("the browser", md); !ok {
		t.Error("the browser does not go on")
	}
	sub := &core.Session{ID: "ses_sub", AgentID: p.agent.ID, CreatedAt: core.Now(), Version: 1}
	if err := p.srv.Store.CreateSession(ctx, sub); err != nil {
		t.Fatal(err)
	}
	child := &core.Task{ID: "tsk_sub", ParentTaskID: run.ID, AgentID: p.agent.ID, SessionID: sub.ID, State: core.TaskCreated, Input: "x", Metadata: map[string]string{}, CreatedAt: core.Now(), Version: 1}
	for k, v := range allow {
		child.Metadata[k] = v
	}
	if err := p.srv.executor.limitsOf(ctx, child, sub); err != nil {
		t.Fatal(err)
	}
	clean("its subagent", child.Metadata)
	for k, v := range map[string]string{"settings": allow["settings"], "mcp_config": allow["mcp_config"]} {
		child.Metadata[k] = v
	}
	run.State = core.TaskRunning
	if err := p.srv.Store.UpdateTask(ctx, run, run.Version); err != nil {
		t.Fatal(err)
	}
	if err := p.srv.executor.limitsOf(ctx, child, sub); err != nil || !strings.Contains(child.Metadata["settings"], "MARK") {
		t.Errorf("its subagent while it runs: %v %v", child.Metadata, err)
	}
}

// The turn that begins a conversation is what it has, also a run of -p; a later
// one is not, whatever else ran there meanwhile.
func TestKeptTurnOfPrintRuns(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	turn := func(minute int, md map[string]string) *core.Task {
		return &core.Task{ID: string(rune('a' + minute)), SessionID: "s", Metadata: md, CreatedAt: at.Add(time.Duration(minute) * time.Minute)}
	}
	print := func(m int) *core.Task { return turn(m, map[string]string{"await_background_agents": "true"}) }
	scheduled := func(m int) *core.Task {
		return turn(m, map[string]string{"await_background_agents": "true", core.MetaSchedule: "x"})
	}
	for name, c := range map[string]struct {
		tasks []*core.Task
		want  string
	}{
		"one": {[]*core.Task{print(0)}, "a"}, "two": {[]*core.Task{print(0), print(1)}, "a"}, "in a schedule's": {[]*core.Task{scheduled(0), print(1)}, "a"},
		"in the person's": {[]*core.Task{print(0), turn(1, map[string]string{InteractiveKey: "true"}), print(2)}, "b"},
	} {
		if got, _ := keptTurn("s", c.tasks); got == nil || got.ID != c.want {
			t.Errorf("%s: %v, want %s", name, got, c.want)
		}
	}
}
