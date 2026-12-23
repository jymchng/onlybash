package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
)

func TestMemoryAcrossProjectSessions(t *testing.T) {
	home := t.TempDir()
	project, otherProject := t.TempDir(), t.TempDir()
	for _, dir := range []string{project, otherProject} {
		gitDir := filepath.Join(dir, ".git")
		if err := os.Mkdir(gitDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "")
	if err := os.WriteFile(filepath.Join(home, "ONLYBASH.md"), []byte("onlybash-user-instruction"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"ONLYBASH.md", "AGENTS.md", "CLAUDE.md"} {
		if err := os.WriteFile(filepath.Join(project, file), []byte("project-instruction-"+file), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const note = "cross-session project note"
	args, err := json.Marshal(map[string]string{"version": memory.Version(""), "content": note})
	if err != nil {
		t.Fatal(err)
	}
	p := model.NewFake([]model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "mem_1", Name: "auto_memory", Arguments: string(args)}}},
		{Text: "saved"}, {Text: "recalled"}, {Text: "isolated"}, {Text: "disabled"},
	})
	srv, err := New(t.Context(), testConfig(t), Options{Provider: p, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	agent, seed := seedAgentAndTask(t, srv, "seed")
	run := func(index int, dir string, permission core.PermissionMode) *core.Task {
		t.Helper()
		task := &core.Task{
			ID: fmt.Sprintf("tsk_memory_%d", index), AgentID: agent.ID,
			State: core.TaskAccepted, Input: "Task", Execution: seed.Execution,
			Metadata: map[string]string{ProjectDirKey: dir}, CreatedAt: core.Now(), Version: 1,
		}
		task.Execution.PermissionMode = permission
		if err := srv.Store.CreateTask(t.Context(), task); err != nil {
			t.Fatal(err)
		}
		if err := srv.executor.Run(t.Context(), task.ID); err != nil {
			t.Fatal(err)
		}
		out := waitTask(t, srv, task.ID)
		if out.State != core.TaskCompleted {
			t.Fatalf("task %d: %s (%s)", index, out.State, out.Error)
		}
		return out
	}
	first := run(1, project, core.PermAuto)
	second := run(2, project, core.PermAuto)
	run(3, otherProject, core.PermAuto)
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "1")
	run(4, project, core.PermAuto)

	reqs := p.Requests()
	if len(reqs) != 5 || first.SessionID == second.SessionID {
		t.Fatalf("requests=%d first=%s second=%s", len(reqs), first.SessionID, second.SessionID)
	}
	for _, marker := range []string{"onlybash-user-instruction", "project-instruction-ONLYBASH.md", "project-instruction-AGENTS.md", "project-instruction-CLAUDE.md"} {
		if !strings.Contains(reqs[0].System, marker) {
			t.Errorf("missing %s from prompt", marker)
		}
	}
	if !strings.Contains(reqs[1].System, note) || !strings.Contains(reqs[2].System, note) {
		t.Fatal("saved notes were not loaded in the subsequent turns and sessions")
	}
	if strings.Contains(reqs[3].System, note) {
		t.Error("notes leaked to a different project")
	}
	if strings.Contains(reqs[4].System, note) {
		t.Error("disabled notes still present")
	}
	for _, tool := range reqs[4].Tools {
		if tool.Name == "auto_memory" {
			t.Error("disabled tool still registered")
		}
	}
	if !strings.Contains(reqs[4].System, "project-instruction-AGENTS.md") {
		t.Error("disabling auto memory removed instructions")
	}
}

// A run never asks about imports from outside: they wait for the answer, are
// reported, and a deny rule holds after a yes.
func TestImportsInARun(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("USERPROFILE", userHome)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	for path, text := range map[string]string{
		filepath.Join(userHome, "mine.md"):   "my-own-rule",
		filepath.Join(userHome, "key.md"):    "secret-key",
		filepath.Join(project, "in.md"):      "inner-rule",
		filepath.Join(project, "CLAUDE.md"):  "@in.md @~/mine.md @~/key.md",
		filepath.Join(home, "settings.json"): `{"permissions":{"deny":["Read(~/key.md)"]}}`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := model.NewFake([]model.FakeTurn{{Text: "one"}, {Text: "two"}})
	srv, err := New(t.Context(), testConfig(t), Options{Provider: p, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	agent, seed := seedAgentAndTask(t, srv, "seed")
	for i := range 2 {
		task := &core.Task{
			ID: fmt.Sprintf("tsk_imports_%d", i), AgentID: agent.ID,
			State: core.TaskAccepted, Input: "Task", Execution: seed.Execution,
			Metadata: map[string]string{ProjectDirKey: project}, CreatedAt: core.Now(), Version: 1,
		}
		if err := srv.Store.CreateTask(t.Context(), task); err != nil {
			t.Fatal(err)
		}
		if err := srv.executor.Run(t.Context(), task.ID); err != nil {
			t.Fatal(err)
		}
		waitTask(t, srv, task.ID)
		got := p.Requests()[i].System
		if !strings.Contains(got, "inner-rule") || strings.Contains(got, "secret-key") || strings.Contains(got, "my-own-rule") != (i == 1) {
			t.Errorf("run %d: %s", i, got[strings.LastIndex(got, "\n### "):])
		}
		if err := config.AnswerOutsideImports(project, true); err != nil {
			t.Fatal(err)
		}
	}
}
