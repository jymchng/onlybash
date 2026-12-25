package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// oneToolProvider answers a prompt with one bash call and its result with
// text. Unlike model.Fake it keeps no request.
type oneToolProvider struct {
	calls  int
	answer string // "done" when empty
}

func (*oneToolProvider) Name() string { return "fake" }

func (p *oneToolProvider) Complete(_ context.Context, req model.Request) (*model.Response, error) {
	if req.Judge {
		return model.JudgeAllows()
	}
	p.calls++
	m := model.Message{Role: model.RoleAssistant, Content: p.answer}
	if p.answer == "" {
		m.Content = "done"
	}
	if req.Messages[len(req.Messages)-1].Role == model.RoleUser {
		m.Content = "looking"
		m.ToolCalls = []model.ToolCall{{ID: fmt.Sprintf("call_%d", p.calls), Name: "bash", Arguments: `{"command":"true"}`}}
	}
	return &model.Response{Message: m, Usage: model.Usage{InputTokens: 100, OutputTokens: 10}}, nil
}

// longSession is a per-user daemon's server (state file and session logs)
// with one session that has the given number of transcript entries: turns of
// a prompt, a tool call, its result and an answer, each with its task and
// its events.
type longSession struct {
	srv   *Server
	store *store.Memory
	model *oneToolProvider
	agent *core.Agent
	sid   string
	n     int
}

func newLongSession(tb testing.TB, entries int) *longSession {
	tb.Helper()
	ctx := context.Background()
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	tb.Cleanup(func() { slog.SetDefault(old) })
	dir := tb.TempDir()
	tb.Setenv("ONLYBASH_HOME", filepath.Join(dir, "home"))
	tb.Setenv("DISABLE_AUTO_COMPACT", "1")
	mem, err := store.OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions"), 0)
	if err != nil {
		tb.Fatal(err)
	}
	provider := &oneToolProvider{}
	srv, err := New(ctx, &config.Config{
		APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: dir, Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1",
	}, Options{Version: "test", Provider: provider, Store: mem})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = srv.Close() })
	l := &longSession{srv: srv, store: mem, model: provider}
	l.agent = &core.Agent{
		ID: "agt_long", Name: "long", Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(), Sandbox: core.SandboxConfig{Executor: "local"},
		Version: 1, CreatedAt: core.Now(), UpdatedAt: core.Now(),
	}
	if err := mem.CreateAgent(ctx, l.agent); err != nil {
		tb.Fatal(err)
	}
	l.turn(tb) // makes the session
	session, err := mem.GetSession(ctx, l.sid)
	if err != nil {
		tb.Fatal(err)
	}
	ws, err := srv.executor.workspace(session)
	if err != nil {
		tb.Fatal(err)
	}
	tasks, err := mem.ListTasks(ctx, store.TaskFilter{SessionID: l.sid})
	if err != nil {
		tb.Fatal(err)
	}
	events, err := mem.ListEvents(ctx, tasks[0].ID, 0, 0)
	if err != nil {
		tb.Fatal(err)
	}
	tr := runtime.NewTranscript(filepath.Join(ws, "memory", "transcript.json"))
	text := strings.Repeat("some conversation text ", 10)
	output, _ := json.Marshal(map[string]any{"exit_code": 0, "output": strings.Repeat("a line of tool output\n", 40)})
	at := core.Now().Add(-24 * time.Hour)
	for i := 0; i < entries/4; i++ {
		id := fmt.Sprintf("tsk_old%d", i)
		at = at.Add(time.Second)
		call := model.ToolCall{ID: fmt.Sprintf("old_%d", i), Name: "bash", Arguments: `{"command":"go test ./internal/server"}`}
		tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: text, TaskID: id, Timestamp: at})
		tr.Append(runtime.TranscriptEntry{Role: model.RoleAssistant, Content: text, ToolCalls: []model.ToolCall{call}, Timestamp: at})
		tr.Append(runtime.TranscriptEntry{Role: model.RoleTool, Content: string(output), ToolCallID: call.ID, Name: "bash", Timestamp: at})
		tr.Append(runtime.TranscriptEntry{Role: model.RoleAssistant, Content: text, Timestamp: at})
		task := *tasks[0]
		task.ID, task.CreatedAt, task.Input, task.Result = id, at, text, text
		if err := mem.CreateTask(ctx, &task); err != nil {
			tb.Fatal(err)
		}
		batch := make([]*core.Event, len(events))
		for j, ev := range events {
			e := *ev
			e.ID, e.TaskID, e.Seq = core.NewID(core.PrefixEvent), id, 0
			batch[j] = &e
		}
		if err := mem.AppendEvents(ctx, batch); err != nil {
			tb.Fatal(err)
		}
	}
	if err := tr.Save(); err != nil {
		tb.Fatal(err)
	}
	l.turn(tb) // the first turn on this history warms what is kept
	return l
}

// turn runs one whole turn: the task, two model calls and one tool call.
func (l *longSession) turn(tb testing.TB) {
	tb.Helper()
	ctx := context.Background()
	l.n++
	task := &core.Task{
		ID: fmt.Sprintf("tsk_new%d", l.n), AgentID: l.agent.ID, SessionID: l.sid, State: core.TaskAccepted,
		Input: "do it", Execution: l.agent.Execution, CreatedAt: core.Now(), Version: 1,
	}
	if err := l.store.CreateTask(ctx, task); err != nil {
		tb.Fatal(err)
	}
	l.srv.executor.execute(ctx, task, l.agent)
	if task.State != core.TaskCompleted {
		tb.Fatalf("turn: %s %s", task.State, task.Error)
	}
	l.sid = task.SessionID
}

// BenchmarkLongSessionTurn is one whole turn with one tool call in a session
// that already has this many transcript entries. A long answer is 64 KB: more
// streamed text than the session log keeps.
func BenchmarkLongSessionTurn(b *testing.B) {
	for _, answer := range []string{"short", "long"} {
		for _, n := range []int{100, 2_000, 10_000} {
			b.Run(fmt.Sprintf("%s/%d", answer, n), func(b *testing.B) {
				l := newLongSession(b, n)
				if answer == "long" {
					l.model.answer = strings.Repeat("streamed text ", 64<<10/14)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					l.turn(b)
				}
			})
		}
	}
}

// TestLongSessionTurnBudget guards how much a turn's work grows with the
// session's history, by allocations rather than time: loading the transcript
// does not encode it again.
//
// The answers are short: how often the log of a streamed one is trimmed
// depends on how the event writer's batches fall, which moves a turn by up to
// 5,000 allocations, more than two for each earlier entry here. That trimming
// leaves the other turns alone is TestSessionLogsTrimIgnoresTheRestOfTheLog.
func TestLongSessionTurnBudget(t *testing.T) {
	const few, many, turns = 100, 2_100, 5
	measure := func(entries int) (allocs, size float64) {
		l := newLongSession(t, entries)
		l.turn(t)
		var before, after goruntime.MemStats
		goruntime.ReadMemStats(&before)
		for i := 0; i < turns; i++ {
			l.turn(t)
		}
		goruntime.ReadMemStats(&after)
		return float64(after.Mallocs-before.Mallocs) / turns, float64(after.TotalAlloc-before.TotalAlloc) / turns
	}
	allocsFew, sizeFew := measure(few)
	allocsMany, sizeMany := measure(many)
	perEntry := (allocsMany - allocsFew) / (many - few)
	bytesPerEntry := (sizeMany - sizeFew) / (many - few)
	t.Logf("each earlier entry: %.1f allocations, %.0f bytes", perEntry, bytesPerEntry)
	if perEntry > 7 { // 6, and a little for what else runs
		t.Errorf("each earlier entry costs a turn %.1f allocations, budget 7", perEntry)
	}
	if bytesPerEntry > 10_000 {
		t.Errorf("each earlier entry costs a turn %.0f bytes, budget %d", bytesPerEntry, 10_000)
	}
}
