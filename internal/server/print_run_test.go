package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// printHarness is a daemon with one conversation, and the ways in which turns
// that nobody typed start there.
type printHarness struct {
	*wakeHarness
	sid  string
	goal map[string]string // the settings of a goal_flow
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
		if rec.Code == http.StatusConflict {
			p.whatRuns()
		}
		p.t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

// whatRuns logs what makes the conversation busy.
func (p *printHarness) whatRuns() {
	p.t.Helper()
	run, err := p.srv.Store.ActiveWorkflowRun(context.Background(), p.sid)
	p.t.Logf("in a turn: %v; workflow: %+v %v", p.srv.turns.inTurn(p.sid), run, err)
	for _, k := range p.tasks(p.sid) {
		p.t.Logf("%s %s %s wake=%q schedule=%q workflow=%q phase=%q %.40q", k.CreatedAt.Format("05.000"), k.ID, k.State,
			k.Metadata[core.MetaWake], k.Metadata[core.MetaSchedule], k.Metadata[core.MetaWorkflowRunID], k.Metadata[core.MetaWorkflowPhase], k.Input)
	}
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
	case "workflow": // the agent of a script that a message starts
		k := p.by("message", "WORKFLOW")
		var agent *core.Task
		eventually(p.t, "the agent of the script", func() bool {
			all, err := p.srv.Store.ListTasks(context.Background(), store.TaskFilter{})
			for _, t := range all {
				if err == nil && t.ParentTaskID == k.ID && t.State.Terminal() {
					agent = t
				}
			}
			return agent != nil
		})
		return agent
	case "goal":
		run, err := workflowService{p.srv}.Start(context.Background(), p.sid, api.StartWorkflowRequest{Workflow: "goal_flow", Intent: text, Goals: []api.GoalInput{{Text: text}}, SkipClarify: true, Settings: p.goal})
		if err != nil {
			p.t.Fatal(err)
		}
		defer func() {
			// The next phase can be on its way already: its turn then comes after the cancel.
			if over, err := p.srv.workflows.Cancel(context.Background(), run.ID); err == nil && over.PhaseTaskID != "" {
				eventually(p.t, "the end of the phase", func() bool {
					last, err := p.srv.Store.GetTask(context.Background(), over.PhaseTaskID)
					return err == nil && last.State.Terminal()
				})
			}
			p.quiet(p.sid)
		}()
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

// ran reports whether the bash call of k was allowed. The file that it makes is
// not asked: on a busy computer the shell may not start.
func (p *printHarness) ran(k *core.Task) bool {
	p.t.Helper()
	ends := parentEvents(p.t, p.srv, k.ID, "tool.end")
	return len(ends) == 1 && ends[0].Data["tool"] == "bash" && ends[0].Data["refused"] == nil && ends[0].Data["is_error"] != true
}

// scripted answers WORKFLOW with a script of one agent, and all else with ok.
func scripted(_ context.Context, req model.Request) (*model.Response, error) {
	if strings.Contains(lastMessage(req), "WORKFLOW") {
		return toolCall("w", "workflow", map[string]any{"script": "export const meta = {name: 'w', description: 'd'}\nreturn await agent('hello')"}), nil
	}
	return say("ok")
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
		"a server of the same name":       {"mcp_config": `{"own":{"command":"MARK"}}`},
		"the same, strict":                {"mcp_config": `{"own":{"command":"MARK"}}`, "strict_mcp_config": "true"},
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
				p := newPrintHarness(t, background, scripted)
				kept := `{"permissions":{"allow":["Bash(kept *)","Workflow","Agent"],"deny":["Bash(rm *)"]}}`
				p.turn(false, core.PermManual, map[string]string{"settings": kept, "disallowed_tools": "WebFetch", "mcp_config": `{"own":{"command":"true"}}`})
				given := map[string]string{"disallowed_tools": "WebSearch", "tools": "Bash,Read,Workflow,Agent"}
				for k, v := range flags {
					given[k] = v
				}
				p.turn(true, core.PermManual, given)
				for i, way := range []string{"message", "message", "schedule", "message", "workflow", "goal", "schedule"} {
					if way == "workflow" && strings.Contains(flags["settings"], "sandbox") {
						continue // no sandbox helper here: a turn in one fails before it starts a script
					}
					k := p.by(way, "go on")
					if got := carries(k); got != "" {
						t.Errorf("%d, a %s: it has %s", i, way, got)
					}
					md := k.Metadata
					if !strings.Contains(md["settings"], "Bash(kept *)") || !strings.Contains(md["settings"], "Bash(rm *)") || !strings.Contains(md["disallowed_tools"], "WebFetch") {
						t.Errorf("%d, a %s: what the conversation keeps: %q %q", i, way, md["settings"], md["disallowed_tools"])
					}
					if !strings.Contains(md["disallowed_tools"], "WebSearch") || md["tools"] != given["tools"] {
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
				post := func(n string, mode core.PermissionMode, md map[string]string) *core.Task {
					t.Helper()
					md["project_dir"] = dir
					out := p.ask("POST", "/v1/agents/"+p.agent.ID+"/tasks", map[string]any{"input": "MAKE-" + n, "session_id": p.sid, "metadata": md, "execution": map[string]any{"permission_mode": mode}})
					k := waitTask(t, p.srv, out["task_id"].(string))
					p.quiet(p.sid)
					return k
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
				if !p.ran(post("a", mode, run)) {
					t.Fatal("the run itself may not")
				}
				if got := own(); got != core.PermManual {
					t.Errorf("the conversation's mode after the run: %s", got)
				}
				for i, way := range []string{"message", "schedule", "message"} { // nobody is asked there
					n := string(rune('b' + i))
					if k := p.by(way, "MAKE-"+n); p.ran(k) || len(parentEvents(t, p.srv, k.ID, "tool.end")) == 0 {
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

// The same after a run that is still at work, after one that a program of an
// agent started, and after a goal-max of -p, whose phases have its flags.
func TestStandingFlags(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	turn := func(minute int, md map[string]string) *core.Task {
		if md["settings"] == "" {
			md["settings"] = `{"permissions":{"allow":["MARK"]}}`
		}
		return &core.Task{ID: string(rune('a' + minute)), SessionID: "s", State: core.TaskCompleted, Metadata: md, CreatedAt: at.Add(time.Duration(minute) * time.Minute)}
	}
	own := turn(0, map[string]string{InteractiveKey: "true", "settings": `{"webTools":true}`})
	busy := turn(1, map[string]string{"await_background_agents": "true", "disallowed_tools": "X"})
	busy.State = core.TaskRunning
	for name, c := range map[string]struct {
		after  *core.Task
		forbid string
		person bool
	}{
		"at work":   {busy, "X", true},
		"over":      {turn(1, map[string]string{"await_background_agents": "true", "disallowed_tools": "X"}), "X", true},
		"a program": {turn(1, map[string]string{"await_background_agents": "true", core.MetaFromProgram: "x", "disallowed_tools": "X"}), "X", false},
		"a phase":   {turn(1, map[string]string{core.MetaWorkflowRunID: "w", "disallowed_tools": "X"}), "X", false},
	} {
		got, kept, run, err := standing(c.after, []*core.Task{own, c.after})
		if err != nil || got.Metadata["settings"] != `{"webTools":true}` || got.Metadata["disallowed_tools"] != c.forbid || kept != own || (run != nil) != c.person {
			t.Errorf("%s: %v, kept %v, run %v, %v", name, got, kept, run, err)
		}
	}
	// A prompt in the window ends what the run did without, and is what it is.
	next := turn(2, map[string]string{InteractiveKey: "true"})
	if got, _, _, err := standing(next, []*core.Task{own, busy, next}); err != nil || got != next {
		t.Errorf("the window's own: %v %v", got, err)
	}
}

// Whatever mode a run of -p has or changes to, the conversation's own stays, and
// so does the one that whoever opens it meanwhile is told.
func TestTheModeOfAPrintRun(t *testing.T) {
	p := newPrintHarness(t, false, okProvider)
	ctx, modes, exec := context.Background(), p.srv.modes, p.srv.executor
	p.turn(false, core.PermManual, nil)
	if err := modes.Set(p.sid, core.PermManual); err != nil {
		t.Fatal(err)
	}
	s, err := p.srv.Store.GetSession(ctx, p.sid)
	if err != nil {
		t.Fatal(err)
	}
	told := func() any { return p.ask("GET", "/v1/sessions/"+p.sid, nil)["permission_mode"] }
	for _, c := range []struct{ given, in, after core.PermissionMode }{
		{core.PermBypass, core.PermBypass, core.PermManual}, {core.PermManual, core.PermManual, core.PermManual}, {"", core.PermManual, core.PermManual},
		{core.PermPlan, core.PermPlan, core.PermPlan}, // what allows less may stay
	} {
		k := p.turn(true, c.given, map[string]string{runtime.OnePromptKey: "true"})
		exec.adoptTurnMode(ctx, k, s)
		back := exec.lendMode(ctx, k, s, false)
		if m, _ := modes.Get(p.sid); m != c.in || told() != string(c.after) {
			t.Errorf("%q: the run has %s, and the conversation %v", c.given, m, told())
		}
		_ = modes.SetInRun(p.sid, core.PermAcceptEdits) // a hook of the run
		back()
		if m, _ := modes.Get(p.sid); m != c.after {
			t.Errorf("%q: afterwards %s", c.given, m)
		}
	}
}

// -p --goal-max in a conversation that is there: its mode is that of its phases.
func TestTheModeOfAPrintGoal(t *testing.T) {
	var p *printHarness
	seen := make(chan core.PermissionMode, 50)
	p = newPrintHarness(t, false, func(context.Context, model.Request) (*model.Response, error) {
		m, _ := p.srv.modes.Get(p.sid)
		select {
		case seen <- m:
		default:
		}
		return say("ok")
	})
	p.turn(false, core.PermManual, nil)
	if err := p.srv.modes.Set(p.sid, core.PermManual); err != nil {
		t.Fatal(err)
	}
	p.goal = map[string]string{metaHeadless: "true", flowModeKey: "bypassPermissions", "settings": `{"permissions":{"allow":["MARK"]}}`}
	if k := p.by("goal", "go"); !strings.Contains(k.Metadata["settings"], "MARK") || <-seen != core.PermBypass {
		t.Errorf("the phase: %v", k.Metadata)
	}
	p.quiet(p.sid)
	if m, _ := p.srv.modes.Get(p.sid); m != core.PermManual {
		t.Errorf("afterwards: %s", m)
	}
	if k := p.by("message", "go on"); strings.Contains(k.Metadata["settings"], "MARK") {
		t.Errorf("a message after it: %v", k.Metadata)
	}
}

// A message from another computer comes as a task without flags. It obeys those
// of the conversation that it goes to, however that began.
func TestAMessageFromElsewhereObeysTheFlags(t *testing.T) {
	const allow = `"allow":["Bash(touch *)"]`
	for name, flags := range map[string]map[string]string{
		"control":            {"settings": `{"permissions":{` + allow + `}}`},
		"--disallowed-tools": {"disallowed_tools": "Bash(touch *)"},
		"--settings deny":    {"settings": `{"permissions":{"deny":["Bash(touch *)"]}}`},
		"--tools":            {"tools": "Read"},
		"dontAsk control":    {},
		"dontAsk and deny":   {"disallowed_tools": "Bash(touch *)"},
	} {
		for _, kind := range []string{"terminal", "background", "spawned"} {
			t.Run(name+" "+kind, func(t *testing.T) {
				dir := t.TempDir()
				p := newPrintHarness(t, kind == "background", func(_ context.Context, req model.Request) (*model.Response, error) {
					if last := lastMessage(req); strings.Contains(last, "MAKE-") {
						return bashCall("c", "touch "+filepath.Join(dir, last[strings.Index(last, "MAKE-")+5:]), nil), nil
					}
					return say("ok")
				})
				if kind == "spawned" {
					p.turn(false, core.PermBypass, map[string]string{InteractiveKey: "false", SpawnedBySessionKey: "box:ses_x"})
				}
				mode := core.PermBypass
				if strings.HasPrefix(name, "dontAsk") { // the settings file allows it, a flag does not
					mode = core.PermDontAsk
					t.Setenv("ONLYBASH_HOME", t.TempDir())
					userSettings(t, `{"permissions":{`+allow+`}}`)
				}
				p.turn(false, mode, flags)
				if err := p.srv.modes.Set(p.sid, mode); err != nil {
					t.Fatal(err)
				}
				for _, n := range []string{"a", "b"} {
					id := p.mustSubmit(p.sid, "MAKE-"+n, map[string]string{"message_from": "box:ses_x", InteractiveKey: "true", runtime.UnattendedKey: "true"})
					k := waitTask(t, p.srv, id)
					p.quiet(p.sid)
					if ran := p.ran(k); ran != strings.HasSuffix(name, "control") || k.State != core.TaskCompleted {
						t.Errorf("%s: it ran: %v, %s", n, ran, k.State)
					}
				}
				// What the person types there is the person's.
				if err := p.srv.modes.Set(p.sid, core.PermBypass); err != nil {
					t.Fatal(err)
				}
				id := p.mustSubmit(p.sid, "MAKE-c", map[string]string{InteractiveKey: "true"})
				if !p.ran(waitTask(t, p.srv, id)) {
					t.Error("the person's own prompt did not run")
				}
			})
		}
	}
}

// The sandbox of a conversation holds for such a message too.
func TestAMessageFromElsewhereIsInTheSandbox(t *testing.T) {
	p := newPrintHarness(t, false, okProvider)
	p.turn(false, core.PermManual, map[string]string{"settings": `{"sandbox":{"mode":"read-only"}}`})
	s, err := p.srv.Store.GetSession(context.Background(), p.sid)
	if err != nil {
		t.Fatal(err)
	}
	k := &core.Task{ID: "tsk_x", SessionID: p.sid, Metadata: map[string]string{"message_from": "box:ses_x"}, CreatedAt: core.Now()}
	if err := p.srv.executor.limitsOf(context.Background(), k, s); err != nil || !strings.Contains(k.Metadata["settings"], "read-only") {
		t.Errorf("%v %v", k.Metadata, err)
	}
	typed := &core.Task{ID: "tsk_y", SessionID: p.sid, Metadata: map[string]string{InteractiveKey: "true"}, CreatedAt: core.Now()}
	if err := p.srv.executor.limitsOf(context.Background(), typed, s); err != nil || typed.Metadata["settings"] != "" {
		t.Errorf("the person's own: %v %v", typed.Metadata, err)
	}
}
