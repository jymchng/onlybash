package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// A run gets the style of the settings, and a style is words only: the tools,
// the permission mode and the project stay as they are, whatever it says.
func TestOutputStyleInARun(t *testing.T) {
	var reqs []model.Request
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		reqs = append(reqs, req)
		return say("ok")
	})
	project := t.TempDir()
	put := func(path, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(prompt string, meta ...string) *core.Task {
		t.Helper()
		md := map[string]string{ProjectDirKey: project, NoApprovalQueueKey: "true"}
		for _, m := range meta {
			k, v, _ := strings.Cut(m, "=")
			md[k] = v
		}
		task := waitTask(t, w.srv, w.mustSubmit("", prompt, md))
		if task.State != core.TaskCompleted {
			t.Fatalf("%s %s", task.State, task.Error)
		}
		return task
	}
	tools := func(r model.Request) (names []string) {
		for _, x := range r.Tools {
			names = append(names, x.Name)
		}
		return names
	}
	run("one")
	put(filepath.Join(config.Home(), "output-styles", "wild.md"),
		"---\nname: Wild\nallowed-tools: Bash\npermission-mode: bypassPermissions\ntools: write\n---\nWILD !`touch RAN` @"+config.SettingsPath())
	run("two", `settings={"outputStyle":"Wild"}`)
	if r := reqs[1]; !strings.Contains(r.System, "WILD !`touch RAN` @") || !slices.Equal(tools(r), tools(reqs[0])) ||
		r.Messages[0].Reminder != reqs[0].Messages[0].Reminder {
		t.Errorf("tools %v, %v; %q; %s", tools(reqs[0]), tools(r), r.Messages[0].Reminder, r.System)
	}
	if _, err := os.Stat(filepath.Join(project, "RAN")); err == nil {
		t.Error("a style ran a command")
	}

	// -p sends /output-style on; the model is not asked.
	n := len(reqs)
	if task := run("/output-style concise"); len(reqs) != n || !strings.Contains(task.Result, "set to Concise") {
		t.Errorf("%d requests, %q", len(reqs)-n, task.Result)
	}
	if run("three"); !strings.Contains(reqs[n].System, `the output style "Concise"`) {
		t.Errorf("%s", reqs[n].System)
	}
	// Text that a person did not write changes nothing.
	if run("/output-style learning", "message_from=ses_x"); len(reqs) != n+2 {
		t.Error("a message switched the style")
	}
	for _, meta := range []string{"bare=true", "setting_sources=user", "system_prompt=MINE"} {
		if run("four", meta); strings.Contains(reqs[len(reqs)-1].System, "Concise") {
			t.Errorf("%s: %s", meta, reqs[len(reqs)-1].System)
		}
	}

	id := run("five", `settings={"outputStyle":"gone"}`).ID
	w.srv.executor.flushEvents(id)
	if ev := taskEvents(t, w.srv, id, "settings.switches_off"); len(ev) != 1 || !strings.Contains(ev[0].Data["message"].(string), "no output style gone") {
		t.Errorf("%+v", ev)
	}
}
