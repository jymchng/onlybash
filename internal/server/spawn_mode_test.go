package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A session is never in a looser mode than the conversation that starts it has
// then, and it keeps what the flags of that conversation took away.
func TestSpawnNeverLooser(t *testing.T) {
	for _, c := range []struct {
		has       core.PermissionMode
		asks      string
		gets      core.PermissionMode
		isToldThe core.PermissionMode
	}{
		{core.PermPlan, "bypassPermissions", core.PermPlan, core.PermBypass},
		{core.PermPlan, "", core.PermPlan, ""},
		{core.PermManual, "auto", core.PermManual, core.PermAuto},
		{core.PermManual, "", core.PermManual, ""},
		{core.PermAuto, "bypassPermissions", core.PermAuto, core.PermBypass},
		{core.PermAuto, "plan", core.PermPlan, ""},
		{core.PermDontAsk, "auto", core.PermDontAsk, core.PermAuto},
		{core.PermBypass, "bypassPermissions", core.PermBypass, ""},
	} {
		srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{{Text: "done"}})
		sp.task.Execution.PermissionMode = core.PermAuto
		sp.task.Metadata["disallowed_tools"], sp.task.Metadata[agentDefinitionKey] = "Bash(git push *)", "x"
		if err := srv.modes.Set(sp.session.ID, c.has); err != nil { // Shift+Tab
			t.Fatal(err)
		}
		ctx, req := context.Background(), runtime.SpawnRequest{Prompt: "p", PermissionMode: c.asks}
		if err := sp.Settle(ctx, &req); err != nil || req.PermissionMode != string(c.gets) || req.Wanted != c.isToldThe {
			t.Errorf("%s asks %q: settled %+v %v", c.has, c.asks, req, err)
		}
		res, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", PermissionMode: c.asks})
		if err != nil {
			t.Fatal(err)
		}
		task := waitTask(t, srv, res.TaskID)
		if m := runPermissionMode(srv.executor, task, &core.Session{ID: res.SessionID}); m != c.gets || res.Mode != c.gets {
			t.Errorf("%s asks %q: runs in %s, says %s", c.has, c.asks, m, res.Mode)
		}
		if task.Metadata["disallowed_tools"] != "Bash(git push *)" || task.Metadata[agentDefinitionKey] != "" || typedByPerson(task) {
			t.Errorf("%s asks %q: %v", c.has, c.asks, task.Metadata)
		}
	}
}

// A subagent in auto mode starts nothing looser than the conversation above
// it, and another computer gets no session without the rules of the flags.
func TestSpawnBounds(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, nil)
	ctx := context.Background()
	if err := srv.modes.Set(sp.session.ID, core.PermPlan); err != nil {
		t.Fatal(err)
	}
	below := &spawner{exec: sp.exec, session: &core.Session{ID: "ses_below"}, task: &core.Task{ID: "tsk_below", ParentTaskID: sp.task.ID, SessionID: "ses_below",
		Metadata: map[string]string{ProjectDirKey: sp.task.Metadata[ProjectDirKey]}, Execution: core.ExecutionConfig{PermissionMode: core.PermAuto}}}
	req := runtime.SpawnRequest{Prompt: "p", PermissionMode: "auto"}
	if err := below.Settle(ctx, &req); err != nil || req.PermissionMode != "plan" {
		t.Errorf("below: %+v %v", req, err)
	}
	for has, gets := range map[core.PermissionMode]string{core.PermPlan: "plan", core.PermManual: "manual", core.PermAcceptEdits: "manual", core.PermAuto: ""} {
		_ = srv.modes.Set(sp.session.ID, has)
		req := runtime.SpawnRequest{Prompt: "p", Host: "box"}
		if err := sp.Settle(ctx, &req); err != nil || req.PermissionMode != gets {
			t.Errorf("%s, another host: %+v %v", has, req, err)
		}
	}
	sp.task.Metadata["disallowed_tools"] = "Bash"
	if err := sp.Settle(ctx, &runtime.SpawnRequest{Prompt: "p", Host: "box"}); err == nil {
		t.Error("another host does not know the flag")
	}
}
