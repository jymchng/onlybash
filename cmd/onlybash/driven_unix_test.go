//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/tui"
)

// Who reads the lines leaves while a command says nothing: no write fails, and
// the turn ends all the same.
func TestPrintReaderLeavesInSilence(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	c, _, sid := goalFlowServer(t, model.NewScript(
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "cd '" + dir + "'; touch began; for i in $(seq 300); do [ -e stopped ] && break; sleep 0.1; done; touch after"})}},
		model.ScriptStep{Text: "done"},
	))
	ctx, stop := context.WithTimeout(context.Background(), 60*time.Second)
	defer stop()
	if err := c.SetPermissionMode(ctx, sid, "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(dir + "/began"); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		_ = r.Close()
	}()
	var errb syncBuffer
	err = tui.Run(ctx, tui.Options{Client: c, AgentID: "agt_g", SessionID: sid, InitialPrompt: "go", Permission: core.PermBypass,
		PrintResult: true, OutputFormat: "json", Out: w, Err: &errb})
	if _, late := os.Stat(dir + "/after"); err == nil || late == nil {
		t.Errorf("it went on: %v", err)
	}
	if tasks, err := c.ListTasks(ctx, map[string]string{"session_id": sid}); err != nil || len(tasks) != 1 || tasks[0].State != core.TaskCancelled {
		t.Errorf("tasks %+v %v", tasks, err)
	}
	_ = os.WriteFile(dir+"/stopped", nil, 0o600)
}
