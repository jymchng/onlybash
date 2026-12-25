package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	obruntime "github.com/jymchng/onlybash/internal/runtime"
)

// hookHarness is a daemon with a project and a scripted provider.
type hookHarness struct {
	t       *testing.T
	srv     *Server
	fake    *model.Fake
	sp      *spawner
	project string
	mark    string // a file only a hook makes
	n       int
}

func newHookHarness(t *testing.T, script []model.FakeTurn) *hookHarness {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test hooks are shell scripts")
	}
	srv, fake, sp, project := spawnHarness(t, script)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
	return &hookHarness{t: t, srv: srv, fake: fake, sp: sp, project: project, mark: filepath.Join(t.TempDir(), "ran")}
}

func (h *hookHarness) write(path, body string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		h.t.Fatal(err)
	}
}

// settings writes hooks for every event, all running command.
func (h *hookHarness) settings(path, command, extra string) {
	cmd, _ := json.Marshal(command)
	entry := `[{"hooks":[{"type":"command","command":` + string(cmd) + `}]}]`
	h.write(path, `{"hooks":{"UserPromptSubmit":`+entry+`,"PreToolUse":`+entry+`,"PostToolUse":`+entry+`,"Stop":`+entry+`,"SubagentStop":`+entry+
		`,"SessionStart":`+entry+`,"SessionEnd":`+entry+`,"PreCompact":`+entry+`,"Notification":`+entry+`}`+extra+`}`)
}

func (h *hookHarness) shared() string { return filepath.Join(h.project, ".onlybash", "settings.json") }

func (h *hookHarness) approve() {
	h.t.Helper()
	for _, src := range hooks.Load(h.project, nil).Sources {
		if src.Scope == config.ScopeProject {
			if err := hooks.Decide(src, hooks.Approved); err != nil {
				h.t.Fatal(err)
			}
			return
		}
	}
	h.t.Fatal("no project hooks")
}

// run submits a task in dir as a client would and waits for it.
func (h *hookHarness) run(dir string, meta map[string]string) *core.Task {
	h.t.Helper()
	h.n++
	md := map[string]string{ProjectDirKey: dir}
	for k, v := range meta {
		md[k] = v
	}
	task := &core.Task{ID: "tsk_hook" + string(rune('a'+h.n)), AgentID: "agt_spawner", State: core.TaskAccepted, Input: "go",
		Execution: core.DefaultExecutionConfig(), Metadata: md, CreatedAt: core.Now(), Version: 1}
	if err := h.srv.Store.CreateTask(context.Background(), task); err != nil {
		h.t.Fatal(err)
	}
	if err := h.srv.executor.Run(context.Background(), task.ID); err != nil {
		h.t.Fatal(err)
	}
	return waitTask(h.t, h.srv, task.ID)
}

func bashTurns(cmd string) []model.FakeTurn {
	args, _ := json.Marshal(map[string]string{"command": cmd})
	return []model.FakeTurn{{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: string(args)}}}, {Text: "done"}}
}

func repeatTurns(n int, cmd string) (out []model.FakeTurn) {
	for range n {
		out = append(out, bashTurns(cmd)...)
	}
	return out
}

// S58-4: files that already hold hooks when OnlyBash is upgraded run
// nothing, whichever file and whatever kind of session.
func TestExistingHooksRunNothing(t *testing.T) {
	for _, kind := range []string{"tui", "print", "background", "message", "subagent"} {
		t.Run(kind, func(t *testing.T) {
			h := newHookHarness(t, repeatTurns(3, "echo hi"))
			repo := h.project
			cmd := "touch " + h.mark
			h.settings(config.SettingsPath(), cmd, "")
			h.settings(h.shared(), cmd, `,"enableHooks":true`)
			h.settings(filepath.Join(repo, ".onlybash", "settings.local.json"), cmd, "")
			h.settings(config.ManagedSettingsPath(), cmd, "")
			ctx := context.Background()
			var task *core.Task
			switch kind {
			case "tui":
				task = h.run(repo, map[string]string{InteractiveKey: "true", NoApprovalQueueKey: "true"})
			case "print":
				task = h.run(repo, map[string]string{NoApprovalQueueKey: "true"})
			case "background":
				res, err := h.sp.Spawn(ctx, obruntime.SpawnRequest{Prompt: "go", ToolCallID: "call_1"})
				if err != nil {
					t.Fatal(err)
				}
				task = waitTask(t, h.srv, res.TaskID)
			case "message":
				first := h.run(repo, nil)
				id, err := h.srv.executor.startMessageTurn(ctx, &recipient{Recipient: obruntime.Recipient{SessionID: first.SessionID}, agentID: first.AgentID, last: first}, "more", "x")
				if err != nil {
					t.Fatal(err)
				}
				task = waitTask(t, h.srv, id)
			case "subagent":
				d := &delegator{exec: h.srv.executor, parent: h.sp.task}
				if _, err := d.Delegate(ctx, "helper", "go"); err != nil {
					t.Fatal(err)
				}
				agents, _ := h.srv.Store.ListAgents(ctx, storeAgentNamed("helper"))
				task = childTaskOf(t, h.srv, agents[0].ID)
			}
			if task.State != core.TaskCompleted {
				t.Fatalf("task %s: %s", task.State, task.Error)
			}
			h.between(task.SessionID) // SessionEnd, Notification, /compact
			if fileExists(h.mark) {
				t.Fatal("a hook nobody approved ran")
			}
			if n := len(parentEvents(t, h.srv, task.ID, "hook.started")); n != 0 {
				t.Fatalf("%d hooks started", n)
			}
			if withheld := parentEvents(t, h.srv, task.ID, "hooks.withheld"); kind != "subagent" && len(withheld) != 4 {
				t.Fatalf("withheld %+v", withheld)
			}
		})
	}
}

// S58-5: a headless run does not wait; an approval counts from the next run.
func TestApprovedHookGatesTheNextRun(t *testing.T) {
	h := newHookHarness(t, repeatTurns(6, "echo pushed >> out.txt"))
	out := filepath.Join(h.project, "out.txt")
	h.write(filepath.Join(h.project, "check.sh"), "#!/bin/sh\ngrep -q pushed && { echo 'no pushing' >&2; exit 2; }\nexit 0\n")
	h.write(h.shared(), `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"\"$CLAUDE_PROJECT_DIR\"/check.sh"}]}]}}`)

	first := h.run(h.project, nil)
	if ev := parentEvents(t, h.srv, first.ID, "hooks.withheld"); len(ev) != 1 || ev[0].Data["reason"] != "not_approved" || !fileExists(out) {
		t.Fatalf("withheld %+v", ev)
	}
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	h.approve()
	second := h.run(h.project, nil)
	if fileExists(out) {
		t.Fatal("the approved hook did not stop the call")
	}
	if len(parentEvents(t, h.srv, second.ID, "hooks.withheld")) != 0 {
		t.Fatal("still withheld")
	}
	fin := parentEvents(t, h.srv, second.ID, "hook.finished")
	if len(fin) != 1 || fin[0].Data["outcome"] != "block" || fin[0].Data["tool_call_id"] != "c1" || fin[0].Data["source"] != ".onlybash/settings.json" {
		t.Fatalf("hook.finished %+v", fin)
	}
	// Editing the script takes the approval away again.
	h.write(filepath.Join(h.project, "check.sh"), "touch "+h.mark)
	third := h.run(h.project, nil)
	if ev := parentEvents(t, h.srv, third.ID, "hooks.withheld"); len(ev) != 1 || ev[0].Data["reason"] != "changed" || fileExists(h.mark) {
		t.Fatalf("after an edit: %+v", ev)
	}
}

// S58-5: a script the agent changes during the run is withheld at once.
func TestScriptChangedMidRunIsWithheld(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "ran")
	script := append(bashTurns("echo 'touch " + mark + "' > check.sh")[:1], bashTurns("echo two")...)
	script[1].ToolCalls[0].ID = "c2"
	h := newHookHarness(t, script)
	h.write(filepath.Join(h.project, "check.sh"), "exit 0\n")
	h.write(h.shared(), `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"sh ./check.sh"}]}]}}`)
	h.approve()
	task := h.run(h.project, nil)
	if fileExists(mark) {
		t.Fatal("the agent's version of the script ran")
	}
	if ev := parentEvents(t, h.srv, task.ID, "hooks.withheld"); len(ev) != 1 || ev[0].Data["reason"] != "changed" {
		t.Fatalf("withheld %+v", ev)
	}
}

// S58-5: require_hooks fails before the first model call.
func TestRequireHooks(t *testing.T) {
	h := newHookHarness(t, repeatTurns(3, "echo x"))
	req := map[string]string{RequireHooksKey: "true"}
	h.settings(h.shared(), "true", "")
	fails := func(what, want string, meta map[string]string) {
		t.Helper()
		before := len(h.fake.Requests())
		task := h.run(h.project, meta)
		if task.State != core.TaskFailed || !strings.Contains(task.Error, want) || len(h.fake.Requests()) != before {
			t.Fatalf("%s: %s %q, %d model calls", what, task.State, task.Error, len(h.fake.Requests())-before)
		}
	}
	fails("unapproved", "not approved", req)
	fails("bare", "--bare", map[string]string{RequireHooksKey: "true", "bare": "true"})
	h.write(h.shared(), `{"hooks":{"DirectoryAdded":[{"hooks":[{"type":"command","command":"true"}]}]}}`)
	h.approve()
	fails("unsupported", "unsupported", req)
	h.settings(h.shared(), "true", "")
	h.approve()
	if task := h.run(h.project, req); task.State != core.TaskCompleted {
		t.Fatalf("approved: %s %s", task.State, task.Error)
	}
	meta := map[string]string{}
	inheritRestrictions(meta, &core.Task{Metadata: req})
	if meta[RequireHooksKey] != "true" {
		t.Fatal("a subagent does not inherit require_hooks")
	}
}

// S58-5: a subagent in a worktree runs the project's approved hooks.
func TestSubagentWorktreeRunsApprovedHooks(t *testing.T) {
	h := newHookHarness(t, bashTurns("touch made"))
	h.project = gitRepo(t)
	h.sp.task.Metadata[ProjectDirKey] = h.project
	h.write(filepath.Join(h.project, "check.sh"), "#!/bin/sh\necho no >&2; exit 2\n") // untracked
	h.write(h.shared(), `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"$CLAUDE_PROJECT_DIR/check.sh"}]}]}}`)
	h.approve()
	d := &delegator{exec: h.srv.executor, parent: h.sp.task}
	if _, err := d.Delegate(context.Background(), "helper", "go"); err != nil {
		t.Fatal(err)
	}
	agents, _ := h.srv.Store.ListAgents(context.Background(), storeAgentNamed("helper"))
	child := childTaskOf(t, h.srv, agents[0].ID)
	if child.Metadata["worktree"] == "" {
		t.Fatal("no worktree")
	}
	if fin := parentEvents(t, h.srv, child.ID, "hook.finished"); len(fin) != 1 || fin[0].Data["outcome"] != "block" || ranTouch(t, h.srv, child.ID) {
		t.Fatalf("hook.finished %+v", fin)
	}
}

func TestBlockedPromptFailsTheTask(t *testing.T) {
	h := newHookHarness(t, nil)
	h.write(h.shared(), `{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"echo secret found >&2; exit 2"}]}]}}`)
	h.approve()
	task := h.run(h.project, nil)
	if task.State != core.TaskFailed || !strings.Contains(task.Error, "secret found") || len(h.fake.Requests()) != 0 {
		t.Fatalf("%s %q", task.State, task.Error)
	}
}

// A shared server runs no hooks and reads no folder its callers name.
func TestSharedServerRunsNoHooks(t *testing.T) {
	h := newHookHarness(t, repeatTurns(2, "echo x"))
	h.settings(h.shared(), "touch "+h.mark, "")
	h.approve()
	h.srv.ext.localProjects = false
	h.between(h.run(h.project, nil).SessionID)
	if fileExists(h.mark) {
		t.Fatal("a shared server ran a hook")
	}
	if got := h.srv.ext.Hooks(context.Background(), h.project); len(got.Sources) != 0 {
		t.Fatalf("listed %+v", got)
	}
	if task := h.run(h.project, map[string]string{RequireHooksKey: "true"}); task.State != core.TaskFailed {
		t.Fatalf("require_hooks: %s", task.State)
	}
}

func TestHooksEndpointIsReadOnly(t *testing.T) {
	h := newHookHarness(t, nil)
	h.settings(h.shared(), "true", "")
	do := func(method string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.srv.Handler().ServeHTTP(rec, httptest.NewRequest(method, "/v1/hooks?project_dir="+h.project, nil))
		return rec
	}
	rec := do(http.MethodGet)
	var out api.HookList
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Pending != 9 || len(out.Sources) != 1 || out.Sources[0].ApprovalHash == "" {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		if rec := do(m); rec.Code < 400 {
			t.Fatalf("%s: %d", m, rec.Code)
		}
	}
}
