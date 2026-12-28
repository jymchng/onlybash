package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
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
				if r.Project != project || r.Model != "fake-1" || r.Provider != "fake" {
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
	waitTask(t, srv, onlyChild(t, srv.Store, task.ID))
	n := counted(3) // the run's two and the subagent's
	if _, err := exec.CheckGoal(ctx, sid, "it works"); err != nil {
		t.Fatal(err)
	}
	n = counted(n + 1)
	_, _ = exec.CompactSession(ctx, sid, &api.CompactRequest{}) // paid for, even when refused
	n = counted(n + 1)
	// All of it belongs to the one conversation, the subagent's part too.
	conversations, err := srv.Store.ListConversationSpending(ctx, "", project, 10)
	if err != nil || len(conversations) != 1 || conversations[0].Session != sid || conversations[0].InputTokens != int64(n)*1_000_000 {
		t.Errorf("%d requests in %s, by conversation %+v %v", n, sid, conversations, err)
	}
}

// Card #166: a run with --no-session-persistence leaves no sum behind, nor do
// its subagent, a goal check and a compaction.
func TestUnsavedRunIsNotCounted(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		st, err := store.OpenMemoryFile(filepath.Join(t.TempDir(), "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		testUnsavedRunIsNotCounted(t, st)
	})
	t.Run("postgres", func(t *testing.T) { testUnsavedRunIsNotCounted(t, openPostgres(t)) })
}

func testUnsavedRunIsNotCounted(t *testing.T, st store.Store) {
	usage := model.Usage{InputTokens: 1000}
	script := []model.FakeTurn{{ToolCalls: []model.ToolCall{{ID: "c1", Name: "task", Arguments: `{"agent_id":"agt_test","input":"look"}`}}, Usage: usage}}
	for range 9 {
		script = append(script, model.FakeTurn{Text: `{"met":false,"reason":"no"}`, Usage: usage})
	}
	fake := model.NewFake(script)
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: t.TempDir(), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	exec := srv.executor
	ctx := context.Background()
	before := core.Spending{Day: "2026-01-02", Project: "/work/a", Model: "m", InputTokens: 5, CostUSD: 1}
	if err := st.AddSpending(ctx, before); err != nil {
		t.Fatal(err)
	}
	_, task := seedAgentAndTask(t, srv, "do it")
	task.Metadata = map[string]string{ProjectDirKey: t.TempDir(), NoSpendingKey: "true"}
	if err := st.UpdateTask(ctx, task, task.Version); err != nil {
		t.Fatal(err)
	}
	if err := exec.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	sid := waitTask(t, srv, task.ID).SessionID
	waitTask(t, srv, onlyChild(t, st, task.ID))
	if _, err := exec.CheckGoal(ctx, sid, "it works"); err != nil {
		t.Fatal(err)
	}
	_, _ = exec.CompactSession(ctx, sid, &api.CompactRequest{})
	if n := len(fake.Requests()); n < 5 {
		t.Fatalf("%d requests: want the run's, the subagent's, the goal check's and the compaction's", n)
	}
	srv.ledger.flush()
	rows, err := st.ListSpending(ctx, "")
	if err != nil || len(rows) != 1 || rows[0] != before {
		t.Errorf("sums changed: %+v %v", rows, err)
	}
}

// The phases of a goal-max run with the flag are not counted either, also when
// the session holds a copied conversation, whose settings they carry on.
func TestUnsavedGoalFlowIsNotCounted(t *testing.T) {
	f := newFlowServer(t, model.NewScript(
		implemented("a"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{"a.go"}}))), true)
	ctx := context.Background()
	if err := f.st.CreateTask(ctx, &core.Task{ID: "tsk_copied", AgentID: f.sess.AgentID, SessionID: f.sess.ID,
		State: core.TaskCompleted, CreatedAt: core.Now(), Version: 1}); err != nil {
		t.Fatal(err)
	}
	run, err := f.s.Workflows().Start(ctx, f.sess.ID, goalflow.Name, "one thing",
		workflow.StartOptions{Goals: []string{"one"}, Settings: map[string]string{NoSpendingKey: "true"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range f.wait(t, run.ID, core.WorkflowCompleted).PhaseTasks {
		task, err := f.st.GetTask(ctx, id)
		if err != nil || task.Metadata[NoSpendingKey] != "true" {
			t.Errorf("phase %s: %v %v", id, task, err)
		}
	}
}

// A reply without a known price is kept as such, and a failed run counts.
func TestSpendingWithoutPriceOrSuccess(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"true"}`}}, Usage: model.Usage{InputTokens: 70, CacheRead: 30}},
		{Err: context.DeadlineExceeded}, {Err: context.DeadlineExceeded}, {Err: context.DeadlineExceeded}, {Err: context.DeadlineExceeded},
	})
	_, task := seedAgentAndTask(t, srv, "do it")
	_ = exec.Run(context.Background(), task.ID)
	ended := waitTask(t, srv, task.ID)
	if s := ended.Spent; s == nil || s.Tokens != 100 || s.CostUSD != nil || s.UnpricedTokens != 100 {
		t.Errorf("the task says %+v: a cost that is not known is nil", s)
	}
	srv.ledger.flush()
	rows, err := srv.Store.ListSpending(context.Background(), "")
	if err != nil || len(rows) != 1 || rows[0].Tokens() != 100 || rows[0].UnpricedTokens != 100 || rows[0].CostUSD != 0 {
		t.Errorf("%+v %v", rows, err)
	}
}

// budgetServer answers every request for a dollar.
func budgetServer(t testing.TB, st store.Store, settings string, fn func(req model.Request) *model.Response) *Server {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modelPricing":{"fake-1":{"input":1,"output":1}}`+settings+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", t.TempDir()
	cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "machine-test", "memory", 30*time.Second
	state := filepath.Join(cfg.DataDir, "state.json") // as the daemon keeps it, when st is nil
	srv, err := New(context.Background(), cfg, Options{Version: "test", Store: st, StatePath: state, Provider: &fnProvider{fn: func(_ context.Context, req model.Request) (*model.Response, error) {
		r := &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "ok"}}
		if fn != nil {
			if own := fn(req); own != nil {
				r = own
			}
		}
		r.Usage = model.Usage{InputTokens: 1_000_000}
		return r, nil
	}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

// budgetTurn runs one turn of the conversation and returns its task.
func budgetTurn(t testing.TB, srv *Server, n int, agentUSD float64, exec core.ExecutionConfig) *core.Task {
	t.Helper()
	ctx, now := context.Background(), core.Now()
	agent := &core.Agent{ID: "agt_test", Name: "t", Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: core.ExecutionConfig{Mode: core.ModeAutonomous, MaxBudgetUSD: agentUSD}, Sandbox: core.SandboxConfig{Executor: "local"}, Version: 1, CreatedAt: now, UpdatedAt: now}
	task := &core.Task{ID: fmt.Sprintf("tsk_%d", n), AgentID: agent.ID, State: core.TaskAccepted, Input: "go", Execution: exec, CreatedAt: now, Version: 1}
	if n == 1 {
		if err := srv.Store.CreateAgent(ctx, agent); err != nil {
			t.Fatal(err)
		}
	} else {
		first, err := srv.Store.GetTask(ctx, "tsk_1")
		if err != nil {
			t.Fatal(err)
		}
		task.SessionID = first.SessionID
	}
	if err := srv.Store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if got, err := srv.Store.GetTask(ctx, task.ID); err == nil && got.State.Terminal() {
			return got
		}
	}
	t.Fatal("the turn did not end")
	return nil
}

func eventCount(t testing.TB, srv *Server, taskID, kind string) (n int) {
	t.Helper()
	srv.executor.flushEvents(taskID)
	evs, err := srv.Store.ListEvents(context.Background(), taskID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Type == kind {
			n++
		}
	}
	return n
}

// Card #358: the default budget is for the whole conversation. It warns once
// at 80%, ends the turn that goes beyond it, and refuses the next one.
func TestDefaultSessionBudget(t *testing.T) {
	run := func(t *testing.T, st store.Store) {
		out := filepath.Join(t.TempDir(), "row.json")
		var asked atomic.Int64
		srv := budgetServer(t, st, `,"defaultSessionBudgetUsd":2.5,"budgetExceededCommand":"cat > '`+filepath.ToSlash(out)+`.tmp' && mv '`+filepath.ToSlash(out)+`.tmp' '`+filepath.ToSlash(out)+`'"`,
			func(req model.Request) *model.Response {
				asked.Add(1)
				for _, m := range req.Messages {
					if strings.Contains(m.Content+m.Reminder, "budget is spent") {
						t.Error("the model was told of the warning")
					}
				}
				return nil
			})
		for n, want := range []struct {
			state   core.TaskState
			warned  int
			request int64
		}{{core.TaskCompleted, 0, 1}, {core.TaskCompleted, 1, 2}, {core.TaskFailed, 0, 3}, {core.TaskFailed, 0, 3}} {
			got := budgetTurn(t, srv, n+1, 0, core.ExecutionConfig{})
			if w := eventCount(t, srv, got.ID, "budget.warning"); got.State != want.state || w != want.warned || asked.Load() != want.request {
				t.Fatalf("turn %d: %s %q, %d warnings, %d requests", n+1, got.State, got.Error, w, asked.Load())
			}
			if want.state == core.TaskFailed && (!strings.Contains(got.Error, "budget exceeded") || !strings.Contains(got.Error, "of its $2.50 (setting defaultSessionBudgetUsd)")) {
				t.Fatalf("turn %d: %q", n+1, got.Error)
			}
			if want.state == core.TaskFailed {
				srv.executor.flushEvents(got.ID)
				evs, err := srv.Store.ListEvents(context.Background(), got.ID, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				i := slices.IndexFunc(evs, func(ev *core.Event) bool { return ev.Type == "task.failed" })
				if cost := evs[i].Data["cost_usd"]; cost != float64(3-n) { // turn 3 paid for a reply, turn 4 for none
					t.Fatalf("turn %d: the client is told of a cost of %v", n+1, cost)
				}
			}
			if n < 3 && (got.Spent == nil || *got.Spent.CostUSD != 1) {
				t.Fatalf("turn %d: %+v", n+1, got.Spent)
			}
			if n == 2 {
				var row struct {
					TaskID string             `json:"task_id"`
					Error  string             `json:"error"`
					Spent  *core.TaskSpending `json:"spent"`
				}
				for end := time.Now().Add(20 * time.Second); row.TaskID == ""; time.Sleep(10 * time.Millisecond) {
					if data, err := os.ReadFile(out); err == nil {
						if err := json.Unmarshal(data, &row); err != nil {
							t.Fatalf("%v: %s", err, data)
						}
					}
					if time.Now().After(end) {
						t.Fatal("budgetExceededCommand did not run")
					}
				}
				if row.TaskID != "tsk_3" || row.Error != got.Error || *row.Spent.CostUSD != 1 {
					t.Fatalf("%+v", row)
				}
			}
		}
	}
	t.Run("memory", func(t *testing.T) { run(t, nil) })
	t.Run("postgres", func(t *testing.T) { run(t, openPostgres(t)) })
}

// The order: the turn's own budget (--max-budget-usd), the agent's, the
// default. "Unlimited" has none.
func TestBudgetOrder(t *testing.T) {
	for name, c := range map[string]struct {
		setting   string
		agent     float64
		turn      core.ExecutionConfig
		completed int // turns of a dollar before one fails; 4: none did
	}{
		"nothing set":            {"", 0, core.ExecutionConfig{}, 4},
		"0 is none":              {`,"defaultSessionBudgetUsd":0`, 0, core.ExecutionConfig{}, 4},
		"the default":            {`,"defaultSessionBudgetUsd":2.5`, 0, core.ExecutionConfig{}, 2},
		"the agent's, higher":    {`,"defaultSessionBudgetUsd":0.5`, 1.5, core.ExecutionConfig{}, 4},
		"the agent's, lower":     {`,"defaultSessionBudgetUsd":9`, 0.5, core.ExecutionConfig{}, 0},
		"the turn's over both":   {`,"defaultSessionBudgetUsd":0.5`, 0.5, core.ExecutionConfig{MaxBudgetUSD: 1.5}, 4},
		"the turn's, lower":      {`,"defaultSessionBudgetUsd":9`, 9, core.ExecutionConfig{MaxBudgetUSD: 0.5}, 0},
		"without limit, by name": {`,"defaultSessionBudgetUsd":0.5`, 0, core.ExecutionConfig{Unlimited: true}, 4},
	} {
		t.Run(name, func(t *testing.T) {
			srv := budgetServer(t, nil, c.setting, nil)
			for n := 1; n <= 4; n++ {
				got := budgetTurn(t, srv, n, c.agent, c.turn)
				if want := n <= c.completed; (got.State == core.TaskCompleted) != want {
					t.Fatalf("turn %d: %s %q", n, got.State, got.Error)
				}
				if n > c.completed {
					return
				}
			}
		})
	}
}

// What a subagent, a goal check and a compaction cost counts against the
// conversation's budget, during the turn and in the next one.
func TestSubagentsCountForTheSessionBudget(t *testing.T) {
	var asked atomic.Int64
	srv := budgetServer(t, nil, `,"defaultSessionBudgetUsd":6.5`, func(req model.Request) *model.Response {
		if asked.Add(1) == 1 {
			return &model.Response{Message: model.Message{Role: model.RoleAssistant,
				ToolCalls: []model.ToolCall{{ID: "c1", Name: "task", Arguments: `{"agent_id":"agt_test","input":"look"}`}}}}
		}
		return nil
	})
	total := 0.0
	add := func(task *core.Task) {
		if task.Spent == nil || task.Spent.CostUSD == nil {
			t.Fatalf("%s %q says no cost", task.State, task.Error)
		}
		total += *task.Spent.CostUSD + task.Spent.OthersUSD
	}
	first := budgetTurn(t, srv, 1, 0, core.ExecutionConfig{})
	add(first)
	// The subagent works in the background and may end after the turn: its
	// cost is then the next turn's.
	others := func() float64 { return first.Spent.OthersUSD + srv.ledger.other(first.SessionID, false) }
	for end := time.Now().Add(20 * time.Second); others() < 1 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if first.State != core.TaskCompleted || others() != 1 {
		t.Fatalf("%s %q: the subagent cost $%v", first.State, first.Error, others())
	}
	if _, err := srv.executor.CheckGoal(context.Background(), first.SessionID, "it works"); err != nil {
		t.Fatal(err)
	}
	if others() != 2 {
		t.Fatalf("the subagent and the goal check cost $%v", others())
	}
	// Each request cost a dollar, whoever made it: the turn that passes 6.5 fails.
	for n := 2; ; n++ {
		turn := budgetTurn(t, srv, n, 0, core.ExecutionConfig{})
		add(turn)
		if failed := turn.State == core.TaskFailed; failed != (total > 6.5) {
			t.Fatalf("turn %d: %s with $%.0f spent: %q", n, turn.State, total, turn.Error)
		} else if failed {
			if total != float64(asked.Load()) {
				t.Fatalf("%d requests of a dollar, $%.0f counted", asked.Load(), total)
			}
			return
		}
	}
}

// Replies are added up before they are written, and none is lost at the end.
func TestLedgerGathers(t *testing.T) {
	st := &slowSpending{Store: store.NewMemory()}
	l := newLedger(st)
	started := time.Now()
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 100 {
				l.add(core.Spending{Day: "2026-12-24", Project: "/a", Model: "m", InputTokens: 1, CostUSD: 1})
			}
		})
	}
	wg.Wait()
	if d := time.Since(started); d > 5*time.Second { // one write after another would take 250 s
		t.Errorf("adding waited for the store: %s", d)
	}
	l.flush()
	rows, err := st.ListSpending(context.Background(), "")
	if err != nil || len(rows) != 1 || rows[0].CostUSD != 5000 || rows[0].InputTokens != 5000 {
		t.Fatalf("%+v %v", rows, err)
	}
	if n := st.writes.Load(); n > 200 {
		t.Errorf("%d writes for 5000 replies", n)
	}
}

type slowSpending struct {
	store.Store
	writes atomic.Int64
}

func (s *slowSpending) AddSpending(ctx context.Context, sp core.Spending) error {
	s.writes.Add(1)
	time.Sleep(50 * time.Millisecond)
	return s.Store.AddSpending(ctx, sp)
}

// BenchmarkConcurrentTurns is 64 conversations side by side, a turn of one
// reply each time (ONLYBASH_TEST_DB_URL adds PostgreSQL).
func BenchmarkConcurrentTurns(b *testing.B) {
	run := func(b *testing.B, st store.Store) {
		srv := budgetServer(b, st, os.Getenv("BENCH_SETTINGS"), nil)
		budgetTurn(b, srv, 1, 0, core.ExecutionConfig{}) // makes the agent
		ctx, id := context.Background(), atomic.Int64{}
		b.SetParallelism(max(1, 64/goruntime.GOMAXPROCS(0)))
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				task := &core.Task{ID: fmt.Sprintf("tsk_b%d", id.Add(1)), AgentID: "agt_test", State: core.TaskAccepted, Input: "go", CreatedAt: core.Now(), Version: 1}
				if err := srv.Store.CreateTask(ctx, task); err != nil {
					b.Error(err)
					return
				}
				if err := srv.executor.Run(ctx, task.ID); err != nil {
					b.Error(err)
					return
				}
				for {
					if got, err := srv.Store.GetTask(ctx, task.ID); err != nil || got.State.Terminal() {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
		})
		b.StopTimer()
		b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "turns/s")
	}
	b.Run("file", func(b *testing.B) { run(b, nil) })
	b.Run("postgres", func(b *testing.B) { run(b, openPostgres(b)) })
}

// BenchmarkRecordSpending is 64 runs of one project and model that record
// replies side by side: the part of a turn that waits for the ledger.
func BenchmarkRecordSpending(b *testing.B) {
	run := func(b *testing.B, st store.Store) {
		srv := budgetServer(b, st, "", nil)
		b.SetParallelism(max(1, 64/goruntime.GOMAXPROCS(0)))
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			spent := srv.spentBy(&core.Task{Metadata: map[string]string{ProjectDirKey: "/work"}}, &runTally{}, "fake", "ses_1", "")
			for pb.Next() {
				spent("fake-1", time.Now(), model.Usage{InputTokens: 10}, 1, true)
			}
		})
		srv.ledger.flush()
		b.StopTimer()
		b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "replies/s")
	}
	b.Run("file", func(b *testing.B) { run(b, nil) })
	b.Run("postgres", func(b *testing.B) { run(b, openPostgres(b)) })
}

// onlyChild is the task of the one subagent of a run. It starts in the
// background, so the run may end before it is there.
func onlyChild(t *testing.T, st store.Store, parent string) (id string) {
	t.Helper()
	eventually(t, "the subagent", func() bool {
		tasks, err := st.ListTasks(context.Background(), store.TaskFilter{ParentTaskID: parent})
		if err != nil || len(tasks) > 1 {
			t.Fatalf("subagents: %v %v", tasks, err)
		}
		if len(tasks) == 1 {
			id = tasks[0].ID
		}
		return id != ""
	})
	return id
}
