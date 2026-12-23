package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// noFiles are the ways a run leaves settings files out.
var noFiles = map[string]map[string]string{
	"--bare":                    {"bare": "true"},
	"--setting-sources project": {"setting_sources": "project"},
	"--setting-sources none":    {"setting_sources": ","},
}

func managedFile(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", path)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The administrator's deny rules hold in a run that leaves the other
// settings files out, and a managed file that cannot be read stops it.
func TestManagedRulesAlwaysApply(t *testing.T) {
	for name, meta := range noFiles {
		for _, broken := range []bool{false, true} {
			data := `{"permissions":{"deny":["Bash(touch *)"]}}`
			if broken {
				data = `{"permissions":{"deny":"Bash(touch *)"}}`
			}
			path := managedFile(t, data)
			task, project, results := sandboxRun(t, `{"permissions":{"deny":["Bash(mkdir *)"]}}`, nil, func(_ *core.Agent, task *core.Task) {
				for k, v := range meta {
					task.Metadata[k] = v
				}
			}, bash("touch ran"), bash("mkdir mine"))
			if _, err := os.Stat(filepath.Join(project, "ran")); err == nil {
				t.Errorf("%s, broken %t: the command the administrator denied ran", name, broken)
			}
			if broken {
				if task.State != core.TaskFailed || len(results) != 0 || !strings.Contains(task.Error, path) {
					t.Errorf("%s, broken: %s %s %v", name, task.State, task.Error, results)
				}
				continue
			}
			if _, err := os.Stat(filepath.Join(project, "mine")); err != nil || task.State != core.TaskCompleted {
				t.Errorf("%s: the user's own rule applied, though left out: %s %s", name, task.State, task.Error)
			}
		}
	}
}

// Bypass mode, forbidden by the administrator, stays forbidden.
func TestManagedModesAlwaysApply(t *testing.T) {
	managedFile(t, `{"permissions":{"disableBypassPermissionsMode":"disable"}}`)
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for name, meta := range noFiles {
		task := &core.Task{Metadata: meta, Execution: core.ExecutionConfig{PermissionMode: core.PermBypass}}
		if m := runPermissionMode(nil, task, nil); m != core.PermManual {
			t.Errorf("%s: mode %s", name, m)
		}
	}
}

// managedRun answers the task tool's child apart from its parent: both try
// the denied command.
func managedRun(ctx context.Context, req model.Request) (*model.Response, error) {
	last := req.Messages[len(req.Messages)-1]
	child := false
	for _, m := range req.Messages {
		child = child || m.Role == model.RoleUser && strings.Contains(m.Content, "CHILD WORK")
	}
	switch {
	case child && last.Role == model.RoleUser:
		return bashCall("c1", "touch child-ran; true", nil), nil
	case !child && last.Role == model.RoleUser && strings.Contains(last.Content, "DELEGATE"):
		return toolCall("p1", "task", map[string]any{"agent_id": "agt_test", "description": "d", "input": "CHILD WORK"}), nil
	case !child && last.Role == model.RoleUser && strings.Contains(last.Content, "SCHEDULED"):
		return bashCall("s1", "touch schedule-ran", nil), nil
	}
	return say("ok")
}

// Subagents of such a run, and schedules, are under the managed rules too.
func TestManagedRulesInSubagentsAndSchedules(t *testing.T) {
	for name, meta := range noFiles {
		w := newWakeHarness(t, managedRun)
		managedFile(t, `{"permissions":{"deny":["Bash(touch *)"]},"subagentWorktrees":false}`)
		project := t.TempDir()
		md := map[string]string{ProjectDirKey: project, NoApprovalQueueKey: "true"}
		for k, v := range meta {
			md[k] = v
		}
		w.agent.Execution.PermissionMode = core.PermBypass
		if err := w.srv.Store.UpdateAgent(context.Background(), w.agent, w.agent.Version); err != nil {
			t.Fatal(err)
		}
		id := w.mustSubmit("", "DELEGATE", md)
		waitTask(t, w.srv, id)
		var end *core.Event
		eventually(t, "the subagent ends", func() bool {
			w.srv.executor.flushEvents(id)
			if evs := taskEvents(t, w.srv, id, "subagent.finished"); len(evs) > 0 {
				end = evs[0]
			}
			return end != nil
		})
		child, _ := end.Data["child_task_id"].(string)
		w.srv.executor.flushEvents(child)
		if tools := taskEvents(t, w.srv, child, "tool.end"); len(tools) != 1 {
			t.Errorf("%s: the subagent did not try: %s", name, toJSON(end.Data))
		}
		if _, err := os.Stat(filepath.Join(project, "child-ran")); err == nil {
			t.Errorf("%s: the denied command ran in a subagent", name)
		}
	}

	w := newWakeHarness(t, managedRun)
	managedFile(t, `{"permissions":{"deny":["Bash(touch *)"]}}`)
	project := t.TempDir()
	w.srv.schedules.start()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 60, ProjectDir: project, Prompt: "SCHEDULED", PermissionMode: "bypassPermissions"})
	w.clock.Advance(time.Minute)
	if r := w.settled(id); r.TaskID == "" {
		t.Fatalf("no run: %s", toJSON(r))
	} else {
		waitTask(t, w.srv, r.TaskID)
	}
	if _, err := os.Stat(filepath.Join(project, "schedule-ran")); err == nil {
		t.Error("the denied command ran in a schedule")
	}
}

// The administrator's sandbox and switches hold as well: without a helper
// the sandbox cannot start, and then nothing runs.
func TestManagedSandboxAndSwitchesAlwaysApply(t *testing.T) {
	for name, meta := range noFiles {
		managedFile(t, `{"sandbox":{"mode":"read-only"}}`)
		set := func(_ *core.Agent, task *core.Task) {
			for k, v := range meta {
				task.Metadata[k] = v
			}
		}
		if task, _, results := sandboxRun(t, `{}`, nil, set, bash("true")); task.State != core.TaskFailed || len(results) != 0 || !strings.Contains(task.Error, "sandbox") {
			t.Errorf("%s: ran without the sandbox: %s %s", name, task.State, task.Error)
		}
		managedFile(t, `{"projectWorkspace":false}`)
		if task, project, _ := sandboxRun(t, `{"projectWorkspace":true}`, nil, set, bash("touch here")); task.State != core.TaskCompleted {
			t.Errorf("%s: %s %s", name, task.State, task.Error)
		} else if _, err := os.Stat(filepath.Join(project, "here")); err == nil {
			t.Errorf("%s: worked in the project folder, though the administrator switched that off", name)
		}
	}
}

// A run for a project does not start when it cannot be told whether it may
// work there: in another folder it would surprise the person.
func TestUnknownProjectWorkspaceStopsTheRun(t *testing.T) {
	for name, meta := range noFiles {
		t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
		task, project, results := sandboxRun(t, `{"projectWorkspace":true,"model":3}`, nil, func(_ *core.Agent, task *core.Task) {
			for k, v := range meta {
				task.Metadata[k] = v
			}
		}, bash("touch ran"))
		if task.State != core.TaskFailed || len(results) != 0 {
			t.Errorf("%s: %s %v", name, task.State, results)
		}
		for _, want := range []string{config.SettingsPath(), "projectWorkspace", "onlybash config check"} {
			if !strings.Contains(task.Error, want) {
				t.Errorf("%s: the message does not name %s: %s", name, want, task.Error)
			}
		}
		if _, err := os.Stat(filepath.Join(project, "ran")); err == nil {
			t.Errorf("%s: the command ran", name)
		}
	}
}

// A run that goes on although a settings file is broken has the switches
// off, and its session is told once.
func TestSwitchesOffAreReportedOnce(t *testing.T) {
	var offered []string
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		for _, tool := range req.Tools {
			offered = append(offered, tool.Name)
		}
		return say("ok")
	})
	user := config.SettingsPath()
	if err := os.MkdirAll(filepath.Dir(user), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, []byte(`{"webTools":false,"model":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	said := func(id string) int {
		w.srv.executor.flushEvents(id)
		evs := taskEvents(t, w.srv, id, "settings.switches_off")
		if len(evs) == 1 && !strings.Contains(toJSON(evs[0].Data), "settings.json") {
			t.Errorf("the file is not named: %s", toJSON(evs[0].Data))
		}
		return len(evs)
	}
	meta := map[string]string{"bare": "true", "tools": "Bash,WebFetch,WebSearch"}
	first := w.mustSubmit("", "one", meta)
	task := waitTask(t, w.srv, first)
	w.quiet(task.SessionID)
	second := w.mustSubmit(task.SessionID, "two", meta)
	waitTask(t, w.srv, second)
	if a, b := said(first), said(second); task.State != core.TaskCompleted || a != 1 || b != 0 {
		t.Errorf("%s %s; told %d and %d times", task.State, task.Error, a, b)
	}
	if all := strings.Join(offered, " "); !strings.Contains(all, "bash") || strings.Contains(all, "web_") {
		t.Errorf("tools offered: %s", all)
	}

	hub := &remoteHub{srv: w.srv}
	if _, err := hub.AcceptSpawn(context.Background(), []byte(`{}`), ""); err == nil || !strings.Contains(err.Error(), "cannot be read") || strings.Contains(err.Error(), user) {
		t.Errorf("a session from another host: %v", err)
	}
}
