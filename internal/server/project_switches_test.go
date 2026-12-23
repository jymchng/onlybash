package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// switchRun is one run in a git project under the given settings: the user's,
// the project's committed ones and its settings.local.json.
type switchRun struct {
	tools     []string // offered to the model
	inProject bool     // where its command ran
	worktree  bool     // its subagent got one
}

func runWithSwitches(t *testing.T, user, shared, local string, meta map[string]string) switchRun {
	t.Helper()
	var mu sync.Mutex
	var out switchRun
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		last := req.Messages[len(req.Messages)-1]
		switch {
		case last.Role == model.RoleUser && strings.Contains(last.Content, "DELEGATE"):
			for _, tool := range req.Tools {
				out.tools = append(out.tools, tool.Name)
			}
			return bashCall("b1", "touch here", nil), nil
		case last.ToolCallID == "b1":
			return toolCall("t1", "task", map[string]any{"agent_id": "agt_test", "description": "d", "input": "CHILD"}), nil
		}
		return say("ok")
	})
	project := t.TempDir()
	for path, data := range map[string]string{
		config.SettingsPath(): user, filepath.Join(project, ".onlybash", "settings.json"): shared,
		filepath.Join(project, ".onlybash", "settings.local.json"): local,
	} {
		if data == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A", "-f"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if args[0] == "add" {
			args = []string{"add", "-A", "-f", "--", ":!.onlybash/settings.local.json"}
		}
		if msg, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, msg)
		}
	}
	md := map[string]string{ProjectDirKey: project, NoApprovalQueueKey: "true"}
	for k, v := range meta {
		md[k] = v
	}
	id := w.mustSubmit("", "DELEGATE", md)
	if task := waitTask(t, w.srv, id); task.State != core.TaskCompleted {
		t.Fatalf("%s %s", task.State, task.Error)
	}
	eventually(t, "the subagent ends", func() bool {
		w.srv.executor.flushEvents(id)
		return len(taskEvents(t, w.srv, id, "subagent.finished")) > 0
	})
	_, out.worktree = taskEvents(t, w.srv, id, "subagent.started")[0].Data["worktree"]
	_, err := os.Stat(filepath.Join(project, "here"))
	out.inProject = err == nil
	return out
}

const (
	allOff = `{"webTools":false,"spawnSessions":false,"projectWorkspace":false,"subagentWorktrees":false}`
	allOn  = `{"webTools":true,"spawnSessions":true,"projectWorkspace":true,"subagentWorktrees":true}`
	// worktrees are made in the project's folder only
	mostOff = `{"webTools":false,"spawnSessions":false,"subagentWorktrees":false}`
)

// A project's file can turn the switches off for the runs in that project,
// and never on (docs/configuration.md, "What a committed file may set").
func TestProjectSwitches(t *testing.T) {
	type want struct{ web, spawn, inProject, worktree bool }
	for name, c := range map[string]struct {
		user, shared, local string
		meta                map[string]string
		want                want
	}{
		"nothing set":              {want: want{true, true, true, true}},
		"committed off":            {shared: allOff, want: want{}},
		"committed off, workspace": {shared: mostOff, want: want{inProject: true}},
		"local off":                {local: allOff, want: want{}},
		"local off, workspace":     {local: mostOff, want: want{inProject: true}},
		"user off, project on":     {user: mostOff, shared: allOn, local: allOn, want: want{inProject: true}},
		"user off, local on":       {user: allOff, local: allOn, want: want{}},
		"project left out":         {shared: allOff, meta: map[string]string{"setting_sources": "user"}, want: want{true, true, true, true}},
	} {
		t.Run(name, func(t *testing.T) {
			r := runWithSwitches(t, c.user, c.shared, c.local, c.meta)
			got := want{slices.Contains(r.tools, "web_fetch"), slices.Contains(r.tools, "spawn_session"), r.inProject, r.worktree}
			if got != c.want {
				t.Errorf("web, spawn, in project, worktree: %+v, want %+v", got, c.want)
			}
		})
	}
}

// A project that takes no sessions from other hosts gets none.
func TestProjectRefusesRemoteSpawn(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	hub := &remoteHub{srv: w.srv}
	spawn := func(dir string) error {
		_, err := hub.AcceptSpawn(context.Background(), []byte(`{"prompt":"p","project_dir":`+toJSON(dir)+`,"origin":{"host":"h","session_id":"s"}}`), "")
		return err
	}
	open, closed := t.TempDir(), t.TempDir()
	for dir, value := range map[string]string{open: "true", closed: "false"} {
		path := filepath.Join(dir, ".onlybash", "settings.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"acceptRemoteSpawn":`+value+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := spawn(open); err != nil {
		t.Errorf("an open project: %v", err)
	}
	if err := spawn(closed); err == nil || !strings.Contains(err.Error(), "acceptRemoteSpawn") {
		t.Errorf("a closed project: %v", err)
	}
}
