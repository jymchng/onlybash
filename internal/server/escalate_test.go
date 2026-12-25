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
	"github.com/jymchng/onlybash/internal/sandbox"
)

func bashOutside(command string) model.ToolCall {
	return model.ToolCall{Name: "bash", Arguments: toJSON(map[string]any{
		"command": command, "unsandboxed": true, "justification": "It writes a cache."})}
}

// S61-11, S61-12: with the real sandbox a write outside fails with a hint;
// approved by the user's rule it works; without a rule nobody is asked in an
// unattended run, and the run goes on. Each decision is an event.
func TestEscalatedRun(t *testing.T) {
	outside := filepath.ToSlash(t.TempDir())
	deny := `"sandbox":{"mode":"workspace-write","filesystem":{"denyWrite":["` + outside + `"]}}`
	rule := `{` + deny + `,"permissions":{"allow":["BashUnsandboxed(touch *)"]}}`
	task, _, results := sandboxRun(t, rule, sandbox.HelperCommand(), nil,
		bash("touch '"+outside+"/a'"),
		bashOutside("touch '"+outside+"/b'"),
		bashOutside("touch '"+outside+"/c'; true"),
		bash("touch '"+outside+"/d'"),
	)
	needSandbox(t, task)
	if task.State != core.TaskCompleted || len(results) != 4 {
		t.Fatalf("%s: %s %v", task.State, task.Error, results)
	}
	files, _ := os.ReadDir(outside)
	if len(files) != 1 || files[0].Name() != "b" {
		t.Errorf("files outside: %v\n%v", files, results)
	}
	transcripts, _ := filepath.Glob(filepath.Join(os.Getenv("ONLYBASH_HOME"), "data/sessions/*/memory/transcript.json"))
	if len(transcripts) != 1 {
		t.Fatalf("transcripts %v", transcripts)
	}
	if data, _ := os.ReadFile(transcripts[0]); strings.Count(string(data), "likely_denied") != 2 || !strings.Contains(string(data), "nobody can be asked here") && !strings.Contains(string(data), "never asks") {
		t.Errorf("what the model was told:\n%s", data)
	}
	if !strings.Contains(results[1], `"unsandboxed":true`) || strings.Contains(results[0], `"unsandboxed"`) {
		t.Errorf("marks: %v", results)
	}
}

// The person is asked through the question route, and the answer covers one
// command.
func TestEscalationAsksThePerson(t *testing.T) {
	outside := filepath.ToSlash(t.TempDir())
	settings := `{"sandbox":{"mode":"workspace-write","filesystem":{"denyWrite":["` + outside + `"]}}}`
	srv, task, _ := sandboxTask(t, settings, sandbox.HelperCommand(), func(_ *core.Agent, task *core.Task) {
		task.Metadata[InteractiveKey] = "true"
		task.Execution.PermissionMode = core.PermAuto
	}, bashOutside("touch '"+outside+"/a'"), bash("touch '"+outside+"/b'"))
	ctx := context.Background()
	asked := 0
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		cur, err := srv.Store.GetTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if cur.State.Terminal() {
			task = cur
			break
		}
		srv.executor.flushEvents(task.ID)
		for _, ev := range taskEvents(t, srv, task.ID, "question.asked")[asked:] {
			asked++
			id, _ := ev.Data["approval_id"].(string)
			apr, err := srv.Store.GetApproval(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if apr.Action != "bash_unsandboxed" || !strings.Contains(apr.Detail, "The agent says: It writes a cache.") {
				t.Errorf("approval %+v", apr)
			}
			if err := srv.Store.AnswerApproval(ctx, id, map[string]string{apr.Questions[0].Question: "Yes, this once"}, "user", core.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	needSandbox(t, task)
	if task.State != core.TaskCompleted || asked != 1 {
		t.Fatalf("%s %s, asked %d", task.State, task.Error, asked)
	}
	if files, _ := os.ReadDir(outside); len(files) != 1 || files[0].Name() != "a" {
		t.Errorf("files outside: %v", files)
	}
	srv.executor.flushEvents(task.ID)
	ev := taskEvents(t, srv, task.ID, "sandbox.escalation")
	if len(ev) != 1 || ev[0].Data["outcome"] != "approved" || ev[0].Data["decided_by"] != "person" ||
		ev[0].Data["justification"] != "It writes a cache." || !strings.Contains(ev[0].Data["command"].(string), filepath.Base(outside)) {
		t.Errorf("events %v", ev)
	}
}

// What a run is told about its sandbox follows the settings.
func TestSandboxInfo(t *testing.T) {
	if SandboxInfo(sandbox.NewLocal(sandbox.Policy{Workspace: t.TempDir()}), nil) != nil {
		t.Error("the plain executor has no sandbox")
	}
	for settings, want := range map[string][2]bool{ // may ask to leave, prompts dropped
		`{"mode":"workspace-write"}`:                                           {true, false},
		`{"mode":"workspace-write","autoAllow":true}`:                          {true, true},
		`{"mode":"workspace-write","autoAllow":true,"backend":"landlock"}`:     {true, false},
		`{"mode":"workspace-write","allowUnsandboxed":false,"autoAllow":true}`: {false, true},
	} {
		// Not in the temporary folder, which commands may write: backend
		// landlock cannot protect OnlyBash's folder there, and says so.
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		home, err := os.MkdirTemp(wd, ".sandbox-home-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(home) })
		t.Setenv("ONLYBASH_HOME", home)
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"sandbox":`+settings+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := config.SandboxSetting()
		if err != nil {
			t.Fatal(err)
		}
		ex, err := ConfinedExecutor(context.Background(), st, sandbox.Policy{Workspace: t.TempDir()}, nil, home, sandbox.NewProber(sandbox.HelperCommand()))
		if err != nil {
			if os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") == "1" {
				t.Fatal(err)
			}
			t.Skip(err)
		}
		got := SandboxInfo(ex, nil)
		_ = ex.Close()
		if got == nil || got.Mode != "workspace-write" || got.AllowUnsandboxed != want[0] || got.AutoAllow != want[1] {
			t.Errorf("%s: %+v", settings, got)
		}
	}
}
