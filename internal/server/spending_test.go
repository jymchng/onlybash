package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// Card #166: a run, its subagent, a goal check and a compaction are each
// counted once, for the project they worked on.
func TestSpendingIsRecorded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modelPricing":{"fake-1":{"input":2,"output":4}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	usage := model.Usage{InputTokens: 1_000_000}
	script := []model.FakeTurn{{ToolCalls: []model.ToolCall{{ID: "c1", Name: "task", Arguments: `{"agent_id":"agt_test","input":"look"}`}}, Usage: usage}}
	for range 9 { // the subagent, the run after it, and the calls between runs
		script = append(script, model.FakeTurn{Text: `{"met":false,"reason":"no"}`, Usage: usage})
	}
	fake := model.NewFake(script)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", t.TempDir()
	cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "machine-test", "memory", 30*time.Second
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	exec := srv.executor
	_, task := seedAgentAndTask(t, srv, "do it")
	project := t.TempDir()
	task.Metadata = map[string]string{ProjectDirKey: project}
	ctx := context.Background()
	if err := srv.Store.UpdateTask(ctx, task, task.Version); err != nil {
		t.Fatal(err)
	}
	// counted compares the sums with the requests the provider answered. A
	// request is known a moment before its reply is recorded.
	counted := func(atLeast int) (requests int) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			requests = len(fake.Requests())
			rows, err := srv.Store.ListSpending(ctx, time.Now().AddDate(0, 0, -1).Format(time.DateOnly))
			if err != nil {
				t.Fatal(err)
			}
			var sum core.Spending
			for _, r := range rows {
				if r.Project != project || r.Model != "fake-1" {
					t.Errorf("row %+v", r)
				}
				sum.Add(r)
			}
			want := core.Spending{InputTokens: int64(requests) * 1_000_000, CostUSD: float64(requests) * 2}
			if requests >= atLeast && sum == want {
				return requests
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d requests, counted %+v", requests, sum)
			}
		}
	}
	if err := exec.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	sid := waitTask(t, srv, task.ID).SessionID
	tasks, err := srv.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: task.ID})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("subagents: %v %v", tasks, err)
	}
	waitTask(t, srv, tasks[0].ID)
	n := counted(3) // the run's two and the subagent's
	if _, err := exec.CheckGoal(ctx, sid, "it works"); err != nil {
		t.Fatal(err)
	}
	n = counted(n + 1)
	_, _ = exec.CompactSession(ctx, sid, "") // paid for, even when refused
	counted(n + 1)
}

// A reply without a known price is kept as such, and a failed run counts.
func TestSpendingWithoutPriceOrSuccess(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"true"}`}}, Usage: model.Usage{InputTokens: 70, CacheRead: 30}},
		{Err: context.DeadlineExceeded}, {Err: context.DeadlineExceeded}, {Err: context.DeadlineExceeded}, {Err: context.DeadlineExceeded},
	})
	_, task := seedAgentAndTask(t, srv, "do it")
	_ = exec.Run(context.Background(), task.ID)
	waitTask(t, srv, task.ID)
	rows, err := srv.Store.ListSpending(context.Background(), "")
	if err != nil || len(rows) != 1 || rows[0].Tokens() != 100 || rows[0].UnpricedTokens != 100 || rows[0].CostUSD != 0 {
		t.Errorf("%+v %v", rows, err)
	}
}
