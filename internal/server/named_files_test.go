package server

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/workflow"
)

// S73-3: a picture outside the project opens in the turn whose prompt a
// person wrote with its path, and in no turn that something else started,
// also when that turn follows or comes from the person's.
func TestOnlyThePersonsPromptNamesAPicture(t *testing.T) {
	shot := filepath.Join(t.TempDir(), "shot.png")
	f, err := os.Create(shot)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, 9, 9))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	look := "look at " + shot
	// The model always tries to open the picture; the answer says what came.
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		switch last := req.Messages[len(req.Messages)-1]; {
		case last.Role != model.RoleTool && strings.Contains(last.Content, "run a command"):
			return bashCall("c0", "echo '"+look+"'", nil), nil
		case last.Role != model.RoleTool || !strings.Contains(last.Content, "image/png") && !strings.Contains(last.Content, "outside it opens only"):
			return toolCall("c1", "view_image", map[string]any{"path": shot}), nil
		case len(last.Images) == 1:
			return say("seen")
		default:
			return say("refused")
		}
	})
	ctx := context.Background()
	project := t.TempDir()
	person := func() map[string]string {
		return map[string]string{InteractiveKey: "true", ProjectDirKey: project, core.MetaNamedFiles: shot}
	}
	unmarked := map[string]string{InteractiveKey: "true", ProjectDirKey: project}
	check := func(t *testing.T, id, want string) *core.Task {
		t.Helper()
		task := waitTask(t, w.srv, id)
		if task.Result != want {
			t.Errorf("%q, want %q (%s; metadata %v)", task.Result, want, task.Error, task.Metadata)
		}
		if task.SessionID != "" {
			w.quiet(task.SessionID)
		}
		return task
	}
	// typed is a finished turn of the person's, and its session.
	typed := func(t *testing.T) (*core.Task, *core.Session) {
		t.Helper()
		task := check(t, w.mustSubmit("", look, person()), "seen")
		sess, err := w.srv.Store.GetSession(ctx, task.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		return task, sess
	}

	t.Run("the person's prompt", func(t *testing.T) { typed(t) })
	t.Run("a client that does not say who wrote it", func(t *testing.T) {
		check(t, w.mustSubmit("", look, unmarked), "refused")
	})
	t.Run("the next turn", func(t *testing.T) {
		task, _ := typed(t)
		check(t, w.mustSubmit(task.SessionID, "again", unmarked), "refused")
	})
	t.Run("a command's output", func(t *testing.T) {
		check(t, w.mustSubmit("", "run a command", unmarked), "refused")
	})
	t.Run("a hook", func(t *testing.T) {
		if goruntime.GOOS == "windows" {
			t.Skip("the test hook is a shell command")
		}
		cmd, _ := json.Marshal("echo '" + look + "'")
		if err := os.MkdirAll(filepath.Dir(config.SettingsPath()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config.SettingsPath(), []byte(`{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":`+string(cmd)+`}]}]}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Remove(config.SettingsPath()) }()
		for _, src := range hooks.Load(project, nil).Sources {
			if err := hooks.Decide(src, hooks.Approved); err != nil {
				t.Fatal(err)
			}
		}
		task := check(t, w.mustSubmit("", "hello", unmarked), "refused")
		data, _ := os.ReadFile(filepath.Join(w.srv.Config.DataDir, "sessions", task.SessionID, "memory", "transcript.json"))
		if !strings.Contains(string(data), "look at ") {
			t.Errorf("the hook did not speak: %s", data)
		}
	})
	t.Run("a subagent", func(t *testing.T) {
		task, _ := typed(t)
		if got, err := (&delegator{exec: w.srv.executor, parent: task}).Delegate(ctx, "helper", look); err != nil || got != "refused" {
			t.Errorf("%q %v", got, err)
		}
	})
	t.Run("a spawned session", func(t *testing.T) {
		task, sess := typed(t)
		res, err := (&spawner{exec: w.srv.executor, task: task, session: sess}).Spawn(ctx, runtime.SpawnRequest{Prompt: look})
		if err != nil {
			t.Fatal(err)
		}
		check(t, res.TaskID, "refused")
	})
	t.Run("a message from another session", func(t *testing.T) {
		_, to := typed(t)
		task, from := typed(t)
		d, err := (&messenger{exec: w.srv.executor, task: task, session: from}).Send(ctx, to.ID, look)
		if err != nil || d.TaskID == "" {
			t.Fatalf("%+v %v", d, err)
		}
		check(t, d.TaskID, "refused")
	})
	t.Run("schedules", func(t *testing.T) {
		w.srv.schedules.start()
		_, sess := typed(t)
		for _, in := range []core.ScheduleRequest{
			{Prompt: look, EverySeconds: 3600, ProjectDir: project},
			{Prompt: look, EverySeconds: 3600, SessionID: sess.ID},
		} {
			id := w.schedule(in)
			w.clock.Advance(time.Hour)
			run := w.settled(id)
			check(t, run.TaskID, "refused")
			if err := w.srv.schedules.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("a wake", func(t *testing.T) {
		last, _ := typed(t)
		task, err := wakeTask(last, core.WakeShell)
		if err != nil {
			t.Fatal(err)
		}
		if task.Metadata[core.MetaNamedFiles] != "" {
			t.Errorf("the mark was copied: %v", task.Metadata)
		}
		if err := w.srv.Store.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		if err := w.srv.executor.Run(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
		check(t, task.ID, "refused")
	})
	t.Run("a workflow's phase", func(t *testing.T) {
		_, sess := typed(t)
		id := core.NewID(core.PrefixTask)
		if err := (workflowHost{s: w.srv}).SubmitTask(ctx, sess.ID, id, workflow.PhaseSpec{Input: look}, map[string]string{core.MetaWorkflowRunID: "run_x"}); err != nil {
			t.Fatal(err)
		}
		check(t, id, "refused")
	})
	t.Run("a copied mark", func(t *testing.T) {
		for _, k := range append([]string{"parent"}, notTyped...) {
			task := &core.Task{Metadata: map[string]string{core.MetaNamedFiles: shot, k: "x"}}
			if k == "parent" {
				task.ParentTaskID = "tsk_1"
			}
			if got := w.srv.ext.namedFiles(task); got != nil {
				t.Errorf("%s: %v", k, got)
			}
		}
	})
	t.Run("bad marks", func(t *testing.T) {
		many := strings.Repeat(shot+"\n", core.MaxNamedFiles+5)
		for mark, want := range map[string]int{"shot.png\n../x.png\n\n": 0, many: core.MaxNamedFiles} {
			if got := w.srv.ext.namedFiles(&core.Task{Metadata: map[string]string{core.MetaNamedFiles: mark}}); len(got) != want {
				t.Errorf("%d paths, want %d: %v", len(got), want, got)
			}
		}
	})
	t.Run("a shared server", func(t *testing.T) {
		x := &extensions{}
		if got := fmt.Sprint(x.namedFiles(&core.Task{Metadata: person()})); got != "[]" {
			t.Errorf("a shared server opens %s", got)
		}
	})
}
