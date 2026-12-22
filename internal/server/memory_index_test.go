package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// S067-12 and acceptance: a run started at the root sees the line, not the
// file's text; so does a delegated run; --bare and the setting remove it.
func TestInstructionIndexInRuns(t *testing.T) {
	project := t.TempDir()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("services/billing/AGENTS.md", "# Billing service\n\nRun make billing-test.\n")

	p := model.NewFake([]model.FakeTurn{{Text: "1"}, {Text: "2"}, {Text: "3"}, {Text: "4"}})
	srv, err := New(t.Context(), testConfig(t), Options{Provider: p, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	agent, seed := seedAgentAndTask(t, srv, "seed")
	run := func(id string, meta map[string]string) *core.Task {
		t.Helper()
		meta[ProjectDirKey] = project
		task := &core.Task{
			ID: id, AgentID: agent.ID, State: core.TaskAccepted, Input: "Task",
			Execution: seed.Execution, Metadata: meta, CreatedAt: core.Now(), Version: 1,
		}
		if err := srv.Store.CreateTask(t.Context(), task); err != nil {
			t.Fatal(err)
		}
		if err := srv.executor.Run(t.Context(), task.ID); err != nil {
			t.Fatal(err)
		}
		return waitTask(t, srv, task.ID)
	}
	parent := run("tsk_index_1", map[string]string{})
	if _, err := (&delegator{exec: srv.executor, parent: parent}).Delegate(context.Background(), "helper", "look"); err != nil {
		t.Fatal(err)
	}
	run("tsk_index_2", map[string]string{"bare": "true"})
	write(".onlybash/settings.json", `{"instructionIndex": false}`)
	run("tsk_index_3", map[string]string{})

	const line = "- \"services/billing/AGENTS.md\" (services/billing/): Billing service\n"
	reqs := p.Requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests", len(reqs))
	}
	for i, want := range []bool{true, true, false, false} {
		if got := strings.Contains(reqs[i].System, line); got != want {
			t.Errorf("request %d has the line: %v, want %v", i, got, want)
		}
		if strings.Contains(reqs[i].System, "billing-test") {
			t.Errorf("request %d has the file's text", i)
		}
	}
}
