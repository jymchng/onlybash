package runtime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/telemetry"
	"github.com/jymchng/onlybash/internal/telemetry/telemetrytest"
)

// counting starts an exporter to a collector on this machine.
func counting(t *testing.T, more map[string]string) (*telemetry.Exporter, *telemetrytest.Collector) {
	t.Helper()
	c := telemetrytest.New(t)
	vars := map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "1", "OTEL_LOGS_EXPORTER": "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT": c.URL}
	for k, v := range more {
		vars[k] = v
	}
	x := telemetry.Start(telemetry.Read(nil, func(name string) string { return vars[name] }), telemetry.Options{Version: "test", User: "u"})
	t.Cleanup(x.Close)
	return x, c
}

// Who let a call run, in Claude Code's words; and only one that ran has a result.
func TestTelemetryCountsDecisions(t *testing.T) {
	answer := func(a string, err error) runtime.AskFunc {
		return func(_ context.Context, qs []core.Question) (map[string]string, error) {
			if a == "always" {
				a = qs[0].Options[1].Label
			}
			return map[string]string{qs[0].Question: a}, err
		}
	}
	for _, c := range []struct {
		name             string
		mode             core.PermissionMode
		ask              runtime.AskFunc
		hook             hooks.Decision
		rules            *runtime.PermissionRules
		decision, source string
	}{
		{name: "mode", mode: core.PermAcceptEdits, decision: "accept", source: "config"},
		{name: "plan", mode: core.PermPlan, decision: "reject", source: "config"},
		{name: "yes", mode: core.PermManual, ask: answer("Yes", nil), decision: "accept", source: "user_temporary"},
		{name: "for the session", mode: core.PermManual, ask: answer("always", nil), decision: "accept", source: "user_temporary"},
		{name: "no", mode: core.PermManual, ask: answer("No", nil), decision: "reject", source: "user_reject"},
		{name: "no, with a word", mode: core.PermManual, ask: answer("use tabs", nil), decision: "reject", source: "user_reject"},
		{name: "esc", mode: core.PermManual, ask: answer("", runtime.ErrDeclined), decision: "reject", source: "user_abort"},
		{name: "hook allows", mode: core.PermManual, hook: hooks.Allow, decision: "accept", source: "hook"},
		{name: "hook refuses", mode: core.PermBypass, hook: hooks.Block, decision: "reject", source: "hook"},
		{name: "a rule beats the hook", mode: core.PermAuto, hook: hooks.Allow, rules: &runtime.PermissionRules{Deny: []string{"Edit(notes.md)"}}, decision: "reject", source: "config"},
	} {
		t.Run(c.name, func(t *testing.T) {
			x, col := counting(t, nil)
			tr := newTestRun(t, toolTurn(call("c1", "write", map[string]any{"path": "notes.md", "content": "one\ntwo\n"})), done())
			tr.cfg.Modes, tr.cfg.Execution.PermissionMode, tr.cfg.Ask, tr.cfg.Rules = runtime.NewModes(), c.mode, c.ask, c.rules
			if c.hook != hooks.None {
				tr.cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{"PreToolUse": says(hooks.Outcome{Decision: c.hook})}}
			}
			tr.cfg.Telemetry = x.Run(telemetry.About{Session: "s"})
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			x.Close()
			got := map[string]telemetrytest.Event{}
			for _, e := range col.Events() {
				got[e.Name] = e
			}
			a, ran := got["tool_decision"].Attrs, got["tool_result"].Attrs
			if a["tool_name"] != "Write" || a["decision"] != c.decision || a["source"] != c.source {
				t.Errorf("%v", a)
			}
			if c.decision == "reject" && ran != nil || c.decision == "accept" && (ran["decision_source"] != c.source || ran["success"] != "true") {
				t.Errorf("result %v", ran)
			}
		})
	}
}

// A tool that the run does not have is no decision about one, and its name is
// the model's invention.
func TestTelemetryOfAnUnknownTool(t *testing.T) {
	x, col := counting(t, nil)
	tr := newTestRun(t, toolTurn(call("c1", "write", map[string]any{"path": "notes.md", "content": "one"})), done())
	tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Write"}} // takes the tool away
	tr.cfg.Telemetry = x.Run(telemetry.About{})
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	x.Close()
	for _, e := range col.Events() {
		if strings.HasPrefix(e.Name, "tool_") {
			t.Errorf("%v", e.Attrs)
		}
	}
}

// The names of a person's MCP server and its tool stay here, whatever the tool
// is registered as.
func TestTelemetryHidesServerTools(t *testing.T) {
	x, col := counting(t, nil)
	tr := newTestRun(t, toolTurn(call("c1", "mcp__secretserver__secrettool", map[string]any{"q": "secretargument"}), call("c2", "secretplain", map[string]any{})), done())
	answer := func(context.Context, json.RawMessage) (string, bool, error) { return "secretresult", false, nil }
	for _, name := range []string{"mcp__secretserver__secrettool", "secretplain"} {
		tr.cfg.ExternalTools = append(tr.cfg.ExternalTools, runtime.ExternalTool{Server: "secretserver", Tool: "secrettool", Call: answer,
			Schema: model.ToolSchema{Name: name, Parameters: map[string]any{"type": "object"}}})
	}
	tr.cfg.Modes, tr.cfg.Execution.PermissionMode = runtime.NewModes(), core.PermBypass
	tr.cfg.Telemetry = x.Run(telemetry.About{})
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	x.Close()
	n := 0
	for _, e := range col.Events() {
		if strings.HasPrefix(e.Name, "tool_") {
			if n++; e.Attrs["tool_name"] != "mcp_tool" {
				t.Errorf("%v", e.Attrs)
			}
		}
	}
	if n != 4 || strings.Contains(col.Text(), "secret") {
		t.Errorf("%d events: %q", n, col.Text())
	}
}
