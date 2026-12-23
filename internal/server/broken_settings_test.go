package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// putBroken writes a settings file with a deny rule and then breaks it.
func putBroken(t *testing.T, path, how string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, mode := `{"permissions":{"deny":["Bash(touch *)"]}}`, os.FileMode(0o600)
	switch how {
	case "syntax":
		data += "}"
	case "type":
		data = `{"permissions":{"deny":"Bash(touch *)"}}`
	case "newer": // keys of another version, and a typo beside the rule
		data = `{"futureKey":{"a":1},"permissions":{"deny":["Bash(touch *)"],"dney":["Bash(ls)"]}}`
	case "access":
		if os.Geteuid() <= 0 {
			t.Skip("needs a user whom file modes bind")
		}
		mode = 0
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// A settings file that cannot be read stops the turn before its first tool
// call, also in bypass mode: its deny rules would silently not apply. One
// with keys this version does not know can be read, and its rules hold.
func TestBrokenSettingsStopTheTurn(t *testing.T) {
	for _, scope := range []string{"user", "project", "local", "managed"} {
		for _, how := range []string{"", "newer", "syntax", "type", "access"} {
			t.Run(scope+" "+how, func(t *testing.T) {
				managed := filepath.Join(t.TempDir(), "managed.json")
				t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
				var path string
				task, project, results := sandboxRun(t, `{}`, nil, func(_ *core.Agent, task *core.Task) {
					project := task.Metadata[ProjectDirKey]
					path = map[string]string{
						"user": config.SettingsPath(), "project": filepath.Join(project, ".onlybash", "settings.json"),
						"local": filepath.Join(project, ".onlybash", "settings.local.json"), "managed": managed,
					}[scope]
					putBroken(t, path, how)
				}, bash("touch ran"))
				if _, err := os.Stat(filepath.Join(project, "ran")); err == nil {
					t.Error("the denied command ran")
				}
				if how == "" || how == "newer" { // the turn runs, and the rule holds
					if task.State != core.TaskCompleted || len(results) != 1 {
						t.Fatalf("%s: %s %v", task.State, task.Error, results)
					}
					return
				}
				if task.State != core.TaskFailed || len(results) != 0 {
					t.Fatalf("%s: %s %v", task.State, task.Error, results)
				}
				for _, want := range []string{path, "onlybash config check", "permission rules of a settings file cannot be read"} {
					if !strings.Contains(task.Error, want) {
						t.Errorf("the message does not name %s: %s", want, task.Error)
					}
				}
			})
		}
	}
}

// An agent that breaks the file is told in the result of that call. Its turn
// goes on under the rules it started with; a subagent does not start.
func TestAgentThatBreaksSettingsIsTold(t *testing.T) {
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
	srv, task, project := sandboxTask(t, `{}`, nil, func(_ *core.Agent, task *core.Task) {
		putBroken(t, filepath.Join(task.Metadata[ProjectDirKey], ".onlybash", "settings.json"), "")
	},
		bash("echo '{' > .onlybash/settings.json"),
		bash("echo still here"),
		bash("touch ran"),
		model.ToolCall{Name: "task", Arguments: `{"agent_id":"agt_test","description":"d","input":"p"}`},
	)
	task = waitTask(t, srv, task.ID)
	srv.executor.flushEvents(task.ID)
	if results := taskEvents(t, srv, task.ID, "tool.end"); task.State != core.TaskCompleted || len(results) != 4 {
		t.Fatalf("%s: %s %s", task.State, task.Error, toJSON(results))
	}
	if _, err := os.Stat(filepath.Join(project, "ran")); err == nil {
		t.Error("the rules of the running turn were lost")
	}
	transcripts, _ := filepath.Glob(filepath.Join(os.Getenv("ONLYBASH_HOME"), "data/sessions/*/memory/transcript.json"))
	var told string
	for _, p := range transcripts {
		data, _ := os.ReadFile(p)
		told += string(data)
	}
	if n := strings.Count(told, "settings_notice"); n != 1 {
		t.Errorf("told %d times, want once:\n%s", n, told)
	}
	// The subagent works in the background, so its end says what happened.
	var ended []core.Event
	for deadline := time.Now().Add(20 * time.Second); len(ended) == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		srv.executor.flushEvents(task.ID)
		for _, ev := range taskEvents(t, srv, task.ID, "subagent.finished") {
			ended = append(ended, *ev)
		}
	}
	if len(ended) != 1 || ended[0].Data["state"] != string(core.TaskFailed) || !strings.Contains(toJSON(ended[0].Data), "onlybash config check") {
		t.Errorf("the subagent was not refused: %s", toJSON(ended))
	}
}

// A schedule and a run with --bare: the first fails and says why, the second
// uses no settings file.
func TestBrokenSettingsElsewhere(t *testing.T) {
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
	w := newWakeHarness(t, okProvider)
	project := t.TempDir()
	putBroken(t, filepath.Join(project, ".onlybash", "settings.json"), "syntax")
	w.srv.schedules.start()
	unnamed := w.schedule(core.ScheduleRequest{EverySeconds: 60, ProjectDir: project})
	named := w.schedule(core.ScheduleRequest{EverySeconds: 60, ProjectDir: project, PermissionMode: "bypassPermissions"})
	w.clock.Advance(time.Minute)
	for _, id := range []string{unnamed, named} {
		if r := w.settled(id); r.Outcome != core.ScheduleRunFailed || !strings.Contains(toJSON(r), "onlybash config check") {
			t.Errorf("%s", toJSON(r))
		}
	}

	task, _, results := sandboxRun(t, `{}`, nil, func(_ *core.Agent, task *core.Task) {
		task.Metadata["bare"] = "true"
		putBroken(t, filepath.Join(task.Metadata[ProjectDirKey], ".onlybash", "settings.json"), "syntax")
	}, bash("true"))
	if task.State != core.TaskCompleted || len(results) != 1 {
		t.Errorf("--bare: %s %s", task.State, task.Error)
	}
}

func rulesOf(t *testing.T, task *core.Task) *runtime.PermissionRules {
	t.Helper()
	p, err := taskPermissionSettings(task)
	if err != nil {
		t.Fatal(err)
	}
	return taskPermissionRules(task, p)
}
