package server

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

func asks(req model.Request, text string) bool {
	return slices.ContainsFunc(req.Messages, func(m model.Message) bool {
		return m.Role == model.RoleUser && strings.HasPrefix(m.Content, text)
	})
}

func callsTool(name, args string) *model.Response {
	return &model.Response{Message: model.Message{Role: model.RoleAssistant,
		ToolCalls: []model.ToolCall{{ID: core.NewID("call_"), Name: name, Arguments: args}}}}
}

// allEnded waits until no task of the store runs, and returns all. A subagent
// in the background counts before it has a task there: the turn that started it
// can be over by then.
func allEnded(t *testing.T, srv *Server) (tasks []*core.Task) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		seen, starting := len(tasks), slices.ContainsFunc(tasks, func(k *core.Task) bool { return srv.shells.RunningAgents(k.SessionID) > 0 })
		var err error
		if tasks, err = srv.Store.ListTasks(context.Background(), store.TaskFilter{}); err != nil {
			t.Fatal(err)
		}
		if len(tasks) == seen && !starting && !slices.ContainsFunc(tasks, func(k *core.Task) bool { return !k.State.Terminal() || srv.executor.active(k.ID) }) {
			return tasks
		}
	}
	for _, k := range tasks {
		t.Logf("%s %q %q, at work: %v", k.State, k.Input, k.Error, srv.executor.active(k.ID))
	}
	t.Fatal("still at work")
	return nil
}

// Card #470: a subagent that never comes to an end, and one of its own, spend
// from the budget of the turn: it warns once, on the turn the person sees, and
// everything stops with a sentence that says how to go on.
func TestBudgetHoldsForSubagents(t *testing.T) {
	for name, c := range map[string]struct {
		setting string
		turn    core.ExecutionConfig
		says    string
	}{
		"of the turn":         {"", core.ExecutionConfig{MaxBudgetUSD: 6.5}, "To go on, send “continue”"},
		"of the conversation": {`,"defaultSessionBudgetUsd":6.5`, core.ExecutionConfig{}, "To go on, raise it with “onlybash config set defaultSessionBudgetUsd"},
	} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int64
			srv := budgetServer(t, nil, c.setting, func(req model.Request) *model.Response {
				n := asked.Add(1)
				switch {
				case n > 50:
					return nil // without a limit it would go on for ever
				case asks(req, "deeper"):
					return callsTool("bash", `{"command":"true"}`)
				case asks(req, "look") && n < 5:
					return callsTool("task", `{"agent_id":"agt_test","input":"deeper"}`)
				case asks(req, "look"):
					return callsTool("bash", `{"command":"true"}`)
				case n == 1:
					return callsTool("task", `{"agent_id":"agt_test","input":"look"}`)
				}
				return nil
			})
			got := budgetTurn(t, srv, 1, 0, c.turn)
			failed := 0
			for _, k := range allEnded(t, srv) {
				if k.ID != got.ID && k.State == core.TaskFailed && strings.Contains(k.Error, "budget exceeded") && strings.Contains(k.Error, "of its $6.50") && strings.Contains(k.Error, c.says) {
					failed++
				}
			}
			// 6 replies of a dollar fit; each agent that waited for one when the
			// seventh came gets no other.
			if n := asked.Load(); n < 7 || n > 12 || failed == 0 {
				t.Errorf("%d requests of a dollar under a limit of 6.50, %d subagents say why they ended", n, failed)
			}
			if n := eventCount(t, srv, got.ID, "budget.warning"); n != 1 {
				t.Errorf("%d warnings", n)
			}
			next := budgetTurn(t, srv, 2, 0, c.turn)
			if c.setting != "" && (next.State != core.TaskFailed || !strings.Contains(next.Error, c.says)) || c.setting == "" && next.State != core.TaskCompleted {
				t.Errorf("the next turn: %s %q", next.State, next.Error)
			}
		})
	}
}

// Print mode waits for its agents in the turn: that ends at the budget too.
func TestBudgetEndsATurnThatWaits(t *testing.T) {
	var asked atomic.Int64
	srv := budgetServer(t, nil, "", func(req model.Request) *model.Response {
		if n := asked.Add(1); n > 50 {
			return nil
		} else if asks(req, "look") {
			return callsTool("bash", `{"command":"true"}`)
		} else if n == 1 {
			return callsTool("task", `{"agent_id":"agt_test","input":"look"}`)
		}
		return nil
	})
	_, task := seedAgentAndTask(t, srv, "go")
	task.Execution.MaxBudgetUSD, task.Metadata = 4.5, map[string]string{"await_background_agents": "true"}
	if err := srv.Store.UpdateTask(context.Background(), task, task.Version); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	got := waitTask(t, srv, task.ID)
	allEnded(t, srv)
	// The fifth reply is over the budget; the other of the two can be waiting for
	// a sixth then.
	if n := asked.Load(); got.State != core.TaskFailed || !strings.Contains(got.Error, ", with its subagents, of its $4.50") || n < 5 || n > 6 {
		t.Errorf("%s %q after %d requests", got.State, got.Error, n)
	}
}

// The agents of a workflow: the warning comes on the turn that started it,
// also when that is over, and the run ends with the sentence.
func TestBudgetHoldsForWorkflows(t *testing.T) {
	src := `export const meta = {name: 'w', description: 'd'}
for (;;) { await agent('AGENT') }`
	var asked atomic.Int64
	srv := budgetServer(t, nil, `,"defaultSessionBudgetUsd":9.5`, func(req model.Request) *model.Response {
		if asked.Add(1) == 1 {
			return callsTool("workflow", fmt.Sprintf(`{"script":%q}`, src))
		}
		return nil
	})
	got := budgetTurn(t, srv, 1, 0, core.ExecutionConfig{PermissionMode: core.PermBypass})
	allEnded(t, srv)
	for end := time.Now().Add(20 * time.Second); len(srv.shells.RunningScripts()) > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the workflow goes on")
		}
	}
	allEnded(t, srv)
	if n := asked.Load(); n < 10 || n > 11 {
		t.Errorf("%d requests of a dollar under a limit of 9.50", n)
	}
	warned := 0
	for _, k := range allEnded(t, srv) {
		warned += eventCount(t, srv, k.ID, "budget.warning")
	}
	if warned != 1 {
		t.Errorf("%d warnings; the first turn: %s %q", warned, got.State, got.Error)
	}
}

// What came near the budget between two turns is said when the next begins,
// once, and again when the limit is another.
func TestBudgetWarningBetweenTurns(t *testing.T) {
	srv := budgetServer(t, nil, `,"defaultSessionBudgetUsd":4.5`, nil)
	first := budgetTurn(t, srv, 1, 0, core.ExecutionConfig{})
	for range 3 { // 4 of 4.50 dollars
		if _, err := srv.executor.CheckGoal(context.Background(), first.SessionID, "it works"); err != nil {
			t.Fatal(err)
		}
	}
	if n := eventCount(t, srv, first.ID, "budget.warning"); n != 0 {
		t.Fatalf("%d warnings after a dollar", n)
	}
	tasks, err := srv.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: first.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	if srv.warned(context.Background(), tasks, 4.5) {
		t.Error("nobody has warned")
	}
	next := budgetTurn(t, srv, 2, 0, core.ExecutionConfig{})
	if n := eventCount(t, srv, next.ID, "budget.warning"); n != 1 {
		t.Errorf("%d warnings when the turn began: %q", n, next.Error)
	}
	if tasks = append(tasks, next); !srv.warned(context.Background(), tasks, 4.5) || srv.warned(context.Background(), tasks, 6) {
		t.Error("the warning is of the limit of 4.50, and of no other")
	}
}

// A subagent whose model has no price: the person who set a budget is told.
func TestBudgetWithAnUnpricedSubagent(t *testing.T) {
	var asked atomic.Int64
	srv := budgetServer(t, nil, "", func(model.Request) *model.Response {
		if asked.Add(1) == 1 {
			return callsTool("task", `{"agent_id":"agt_free","input":"look"}`)
		}
		return nil
	})
	now := core.Now()
	if err := srv.Store.CreateAgent(context.Background(), &core.Agent{ID: "agt_free", Name: "free", Model: "other-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: core.ExecutionConfig{Mode: core.ModeAutonomous}, Sandbox: core.SandboxConfig{Executor: "local"}, Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	got := budgetTurn(t, srv, 1, 0, core.ExecutionConfig{MaxBudgetUSD: 50})
	allEnded(t, srv)
	if n := eventCount(t, srv, got.ID, "budget.unpriced"); n != 1 {
		t.Errorf("told %d times that other-1 has no price", n)
	}
}

// As in Claude Code: a subagent that is in the middle of a long command ends
// when another one uses up the budget, not when the command does.
func TestBudgetEndsASubagentAtOnce(t *testing.T) {
	var asked atomic.Int64
	sleeps := make(chan struct{})
	var once sync.Once
	srv := budgetServer(t, nil, `,"autoCompact":false`, func(req model.Request) *model.Response {
		if n := asked.Add(1); n > 50 {
			return nil
		} else if asks(req, "sleep") {
			once.Do(func() { close(sleeps) })
			return callsTool("bash", `{"command":"sleep 40"}`)
		} else if asks(req, "look") {
			<-sleeps
			time.Sleep(20 * time.Millisecond)
			return callsTool("bash", fmt.Sprintf(`{"command":"echo %d"}`, asked.Load()))
		} else if n == 1 {
			two := callsTool("task", `{"agent_id":"agt_test","input":"look"}`)
			two.Message.ToolCalls = append(two.Message.ToolCalls, callsTool("task", `{"agent_id":"agt_test","input":"sleep"}`).Message.ToolCalls...)
			return two
		}
		return nil
	})
	start := time.Now()
	got := budgetTurn(t, srv, 1, 0, core.ExecutionConfig{MaxBudgetUSD: 4.5})
	slept := false
	for _, k := range allEnded(t, srv) {
		if k.ID != got.ID && strings.HasPrefix(k.Input, "sleep") {
			slept = true
			if k.State != core.TaskFailed || !strings.Contains(k.Error, "of its $4.50") {
				t.Errorf("%s %q", k.State, k.Error)
			}
		}
	}
	if took := time.Since(start); !slept || took > 15*time.Second {
		t.Errorf("the one in a command: %v, all ended after %s", slept, took)
	}
}

// Sixteen agents ask at once near the end of a budget: what goes out fits, but
// for the last reply, and the budget is used to its end.
func TestBudgetOfManyAtOnce(t *testing.T) {
	const reply, limit = 1.0, 20.5
	src := `export const meta = {name: 'w', description: 'd'}
await parallel(Array.from({length: 60}, () => () => agent('AGENT')))`
	for name, call := range map[string]func(n int64) *model.Response{
		"a workflow": func(n int64) *model.Response {
			if n == 1 {
				return callsTool("workflow", fmt.Sprintf(`{"script":%q}`, src))
			}
			return nil
		},
		"subagents": func(n int64) *model.Response {
			if n > 1 {
				return nil
			}
			r := &model.Response{Message: model.Message{Role: model.RoleAssistant}}
			for range 30 {
				r.Message.ToolCalls = append(r.Message.ToolCalls, callsTool("task", `{"agent_id":"agt_test","input":"AGENT"}`).Message.ToolCalls...)
			}
			return r
		},
	} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int64
			srv := budgetServer(t, nil, fmt.Sprintf(`,"defaultSessionBudgetUsd":%g`, limit), func(model.Request) *model.Response {
				n := asked.Add(1)
				if n > 1 {
					time.Sleep(50 * time.Millisecond) // so that they are under way together
				}
				return call(n)
			})
			budgetTurn(t, srv, 1, 0, core.ExecutionConfig{PermissionMode: core.PermBypass})
			for end := time.Now().Add(20 * time.Second); len(srv.shells.RunningScripts()) > 0 && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			allEnded(t, srv)
			// One more when an agent's end began another turn of the main
			// conversation: that does not know what is under way here.
			if n := asked.Load(); float64(n)*reply < limit || float64(n)*reply > limit+2*reply {
				t.Errorf("%d replies of $%g under a limit of $%g", n, reply, limit)
			}
		})
	}
}
