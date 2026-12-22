package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/store"
)

func gfCall(name string, args any) model.ToolCall {
	raw, _ := json.Marshal(args)
	return model.ToolCall{Name: name, Arguments: string(raw)}
}

func gfStep(phase string, calls ...model.ToolCall) model.ScriptStep {
	return model.ScriptStep{Phase: phase, ToolCalls: calls}
}

// goalFlowServer is an in-process server with one session, driven by p.
func goalFlowServer(t *testing.T, p model.Provider) (*client.Client, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "m1", DataDir: filepath.Join(home, "data"), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	s, err := server.New(context.Background(), cfg, server.Options{Version: "test", Provider: p, Store: store.NewMemory()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx, now := context.Background(), core.Now()
	agent := &core.Agent{ID: "agt_g", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.Store.CreateAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	sess := &core.Session{ID: "ses_goal", AgentID: agent.ID, MachineID: "m1", Status: core.SessionRunning,
		CreatedAt: now, UpdatedAt: now, Version: 1, LeaseExpiry: now.Add(time.Minute)}
	if err := s.Store.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	return client.New(hs.URL), hs.URL, sess.ID
}

// S12: -p --goal-max --output-format json runs to the end with nobody to
// ask, prints one result object and exits 0; the goal-max subcommands read
// and steer the finished run.
func TestGoalFlowPrintJSONAndSubcommands(t *testing.T) {
	script := model.NewScript(
		gfStep("decide_goals", gfCall("finalize_goals", map[string]any{"goals": []string{"first", "second"}})),
		gfStep("implement_goal", gfCall("goal_implemented", map[string]any{"summary": "a", "files": []string{"a.go"}})),
		gfStep("verify_goal", gfCall("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})),
		gfStep("implement_goal", gfCall("goal_implemented", map[string]any{"summary": "b", "files": []string{"b.go"}})),
		gfStep("verify_goal", gfCall("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})),
		gfStep("summarize", gfCall("complete_workflow", map[string]any{"summary": "both done", "files": []string{"a.go", "b.go"}})),
	)
	c, url, sid := goalFlowServer(t, script)
	var out, errb bytes.Buffer
	req := client.StartWorkflowRequest{Intent: "two things", SkipClarify: true, Settings: map[string]string{"goal_flow_headless": "true"}}
	code := runGoalFlowPrint(context.Background(), c, sid, req, "json", &out, &errb)
	if code != exitOK {
		t.Fatalf("exit %d: %s %s", code, out.String(), errb.String())
	}
	var res goalFlowResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("result %q: %v", out.String(), err)
	}
	if res.Type != "result" || res.Subtype != "goal_flow" || res.State != "completed" || res.IsError || res.Summary != "both done" ||
		len(res.Goals) != 2 || res.Goals[0].Status != "verified" || len(res.FilesAffected) != 2 || res.SessionID != sid {
		t.Fatalf("result %+v", res)
	}

	cli := func(args ...string) (int, string, string) {
		return run(append(args, "--server", url)...)
	}
	if code, o, e := cli("goal-max", "list"); code != 0 || !strings.Contains(o, res.RunID) || !strings.Contains(o, "done") {
		t.Fatalf("list %d %q %q", code, o, e)
	}
	if code, o, e := cli("goal-max", "show", res.RunID); code != 0 || !strings.Contains(o, "summary: both done") || !strings.Contains(o, " 2. [verified] second") {
		t.Fatalf("show %d %q %q", code, o, e)
	}
	if code, o, _ := cli("goal-max", "logs", res.RunID); code != 0 || !strings.Contains(o, "✓ verified: first") {
		t.Fatalf("logs %d %q", code, o)
	}
	if code, _, e := cli("goal-max", "skip", res.RunID, "9"); code != exitError || !strings.Contains(e, "no goal 9") {
		t.Fatalf("skip out of range %d %q", code, e)
	}
	if code, _, e := cli("goal-max", "frobnicate"); code != exitUsage || !strings.Contains(e, "unknown command") {
		t.Fatalf("unknown %d %q", code, e)
	}
}

// A phase that gives up is answered "Stop": the run fails and print mode
// exits 1 with an error result.
func TestGoalFlowPrintGiveUpExitsOne(t *testing.T) {
	c, _, sid := goalFlowServer(t, model.NewScript()) // every turn idles

	var out, errb bytes.Buffer
	req := client.StartWorkflowRequest{Intent: "impossible", SkipClarify: true, Settings: map[string]string{"goal_flow_headless": "true"}}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	code := runGoalFlowPrint(ctx, c, sid, req, "text", &out, &errb)
	if code != exitError {
		t.Fatalf("exit %d: %q %q", code, out.String(), errb.String())
	}
	if !strings.Contains(errb.String(), "gave up") {
		t.Fatalf("progress %q", errb.String())
	}
}

// Flag validation: a prompt beside --goal-max, a goals file without an
// intent, an empty goals file.
func TestGoalFlowFlagValidation(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "goals.txt")
	if err := os.WriteFile(empty, []byte("# only a comment\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(t.TempDir(), "goals.txt")
	if err := os.WriteFile(good, []byte("# plan\none\n\n  two  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		g      goalFlowFlags
		prompt string
		want   string
	}{
		{goalFlowFlags{intent: "x"}, "also a prompt", "ambiguous"},
		{goalFlowFlags{goalsFile: good}, "", "need --goal-max"},
		{goalFlowFlags{intent: "x", goalsFile: empty}, "", "lists no goals"},
		{goalFlowFlags{intent: "x", goalsFile: "/nonexistent/g"}, "", "--goal-max-goals"},
	} {
		if _, err := tc.g.start(tc.prompt); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.g, err, tc.want)
		}
	}
	s, err := (&goalFlowFlags{intent: " ship ", goalsFile: good, skipClarify: true}).start("")
	if err != nil || s.Intent != "ship" || strings.Join(s.Goals, "|") != "one|two" || !s.SkipClarify {
		t.Fatalf("start %+v %v", s, err)
	}
	if s, err := (&goalFlowFlags{}).start("a prompt"); s != nil || err != nil {
		t.Fatal("no flags should start nothing")
	}
	if code, _, e := run("-p", "--goal-max", "x", "a prompt"); code != exitUsage || !strings.Contains(e, "ambiguous") {
		t.Fatalf("root flags: %d %q", code, e)
	}
}

// ONLYBASH_HANDOVER_MAX_WAIT: a duration, 0 for none, 30m otherwise.
func TestHandoverMaxWait(t *testing.T) {
	for v, want := range map[string]time.Duration{"": 30 * time.Minute, "0": 0, "90s": 90 * time.Second, "soon": 30 * time.Minute, "-1m": 30 * time.Minute} {
		t.Setenv("ONLYBASH_HANDOVER_MAX_WAIT", v)
		if got := handoverMaxWait(); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
}
