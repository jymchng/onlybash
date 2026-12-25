package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #P35: a suggestion and a recap go at the end of the last request as it
// was sent, so that the provider's cache holds; nothing of them stays in the
// conversation, and what they cost is counted.
func TestAside(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modelPricing":{"fake-1":{"input":2,"output":4}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cached := model.Usage{InputTokens: 1000, CacheRead: 5000}
	fake := model.NewFake([]model.FakeTurn{
		{Text: "one", Usage: cached},
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"echo hi"}`}}, Usage: cached}, {Text: "two", Usage: cached},
		{Text: "run the tests", Usage: cached}, // the suggestion
		{Text: "three", Usage: cached},
		{Text: "All is done.", Usage: cached, ToolCalls: []model.ToolCall{{ID: "c2", Name: "bash", Arguments: `{"command":"touch ran"}`}}}, // the recap
		{Text: "four", Usage: model.Usage{InputTokens: 10}},
		{Text: "five", Usage: cached},
	})
	cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", t.TempDir()
	cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "machine-test", "memory", 30*time.Second
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ctx, exec := context.Background(), srv.executor
	_, first := seedAgentAndTask(t, srv, "turn 1")
	first.Execution.PermissionMode = core.PermBypass // no judge asks between the requests
	sid, turns := "", 0
	turn := func(meta map[string]string) {
		t.Helper()
		turns++
		task := first
		if turns > 1 {
			task = &core.Task{ID: fmt.Sprintf("tsk_%d", turns), AgentID: first.AgentID, SessionID: sid, State: core.TaskAccepted,
				Input: fmt.Sprintf("turn %d", turns), Execution: first.Execution, CreatedAt: core.Now(), Version: 1, Metadata: meta}
			if err := srv.Store.CreateTask(ctx, task); err != nil {
				t.Fatal(err)
			}
		} else {
			task.Metadata = meta
			if err := srv.Store.UpdateTask(ctx, task, task.Version); err != nil {
				t.Fatal(err)
			}
		}
		if err := exec.Run(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
		done := waitTask(t, srv, task.ID)
		if done.State != core.TaskCompleted {
			t.Fatalf("turn %d: %s %s", turns, done.State, done.Error)
		}
		sid = done.SessionID
	}
	ask := func(kind runtime.AsideKind, text, skipped string) {
		t.Helper()
		before := len(fake.Requests())
		res, err := exec.Aside(ctx, sid, kind)
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != text || res.Skipped != skipped {
			for i, r := range fake.Requests() {
				t.Logf("request %d: %d messages, the last %+v", i, len(r.Messages), r.Messages[len(r.Messages)-1])
			}
			t.Fatalf("turn %d, %s: %+v, want %q and %q", turns, kind, res, text, skipped)
		}
		if asked := len(fake.Requests()) > before; asked != (skipped == "") || asked != (res.CostUSD != nil) {
			t.Fatalf("turn %d, %s: asked %v, cost %v", turns, kind, asked, res.CostUSD)
		}
	}
	// samePrefix compares the newest request with the one before it.
	samePrefix := func() {
		t.Helper()
		reqs := fake.Requests()
		last, aside := reqs[len(reqs)-2], reqs[len(reqs)-1]
		n := len(last.Messages)
		if len(aside.Messages) != n+2 || !reflect.DeepEqual(aside.Messages[:n], last.Messages) || aside.Messages[n].Role != model.RoleAssistant {
			t.Fatalf("other messages:\n%+v\n%+v", last.Messages, aside.Messages)
		}
		aside.Messages, aside.MaxTokens = last.Messages, last.MaxTokens
		if !reflect.DeepEqual(aside, last) {
			t.Fatalf("another request:\n%+v\n%+v", last, aside)
		}
	}
	on := map[string]string{core.MetaAside: "true"}

	turn(on)
	ask(runtime.AsideSuggestion, "", "short")
	turn(on)
	ask(runtime.AsideRecap, "", "short")
	ask(runtime.AsideSuggestion, "run the tests", "")
	samePrefix()
	if usd := srv.ledger.other(sid, false); usd <= 0 {
		t.Fatal("the suggestion is not counted for the conversation")
	}
	turn(on)
	ask(runtime.AsideRecap, "All is done.", "")
	samePrefix()
	ask(runtime.AsideRecap, "", "again")
	turn(on) // nothing was read from the cache or written to it
	for _, m := range fake.Requests()[len(fake.Requests())-1].Messages {
		if m.Content == "run the tests" || m.Content == "All is done." {
			t.Fatalf("it joined the conversation: %+v", m)
		}
	}
	ask(runtime.AsideSuggestion, "", "cold")
	turn(nil) // the client did not ask for it
	ask(runtime.AsideSuggestion, "", "cold")
	ask(runtime.AsideRecap, "", "cold")

	last := func(age time.Duration, plan bool) *endedTurn {
		return &endedTurn{Ended: &runtime.Ended{At: core.Now().Add(-age), Cached: 1, Plan: plan, Entries: 1}}
	}
	srv.ended.put(sid, last(6*time.Minute, false), time.Minute)
	ask(runtime.AsideRecap, "", "cold")
	srv.ended.put(sid, last(0, true), time.Minute)
	ask(runtime.AsideSuggestion, "", "plan")
	srv.ended.put(sid, last(0, false), time.Minute)
	ask(runtime.AsideSuggestion, "", "changed")
}
