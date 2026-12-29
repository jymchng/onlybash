package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
)

// Card #470: --max-budget-usd is for all messages of a stream-json run
// together. At the budget the rest is not sent: the next message gets a result that
// says how to go on.
func TestBudgetOfAStreamInputRun(t *testing.T) {
	step := model.FakeTurn{Text: "ok", Usage: model.Usage{InputTokens: 1_000_000}}
	script := model.NewFake([]model.FakeTurn{step, step, step, step, step, step, step, step})
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modelPricing":{"fake-1":{"input":1,"output":1}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir()) // not a git project: nothing to snapshot
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", t.TempDir()
	cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "m1", "memory", 30*time.Second
	s, err := server.New(context.Background(), cfg, server.Options{Version: "test", Provider: script})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := core.Now()
	if err := s.Store.CreateAgent(context.Background(), &core.Agent{ID: "agt_g", Name: "main", Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	w := pipeStdin(t)
	for _, text := range []string{"one", "two", "three", "four"} {
		_, _ = w.WriteString(userLine(text))
	}
	_ = w.Close()
	code, out, errb := run("-p", "--server", hs.URL, "--agent", "agt_g", "--verbose", "--max-budget-usd", "1.5",
		"--input-format", "stream-json", "--output-format", "stream-json")
	asked := 0
	for _, r := range script.Requests() {
		for _, text := range []string{"one", "two", "three", "four"} {
			if last := r.Messages[len(r.Messages)-1]; strings.HasPrefix(last.Content, text) {
				asked++
			}
		}
	}
	if code == exitOK || asked != 2 || strings.Count(out, `"type":"result"`) != 3 || strings.Count(out, `"subtype":"error_max_budget_usd"`) != 2 ||
		!strings.Contains(errb, "$2.00 of the $1.50 of --max-budget-usd is spent") || !strings.Contains(errb, "--resume ses_") {
		t.Errorf("exit %d after %d messages:\n%s\n%s", code, asked, out, errb)
	}
}
