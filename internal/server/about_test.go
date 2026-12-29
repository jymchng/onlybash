package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #402: what onlybash -p tells a script comes from task.started and the
// turn's last event, for a client that asked.
func TestTurnIsDescribedToAScript(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modelPricing":{"fake-1":{"input":2,"output":4}},"permissions":{"deny":["Bash(rm:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agents", "looker.md"), []byte("---\nname: looker\ndescription: Looks\n---\nLook."), 0o600); err != nil {
		t.Fatal(err)
	}
	usage := model.Usage{InputTokens: 1000, CacheRead: 10, CacheWrite: 20}
	call := func(name, args string) model.FakeTurn {
		return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c-" + name, Name: name, Arguments: args}}, Usage: usage}
	}
	script := []model.FakeTurn{call("bash", `{"command":"rm x"}`), call("task", `{"agent_id":"agt_test","input":"look","wait":true}`),
		{Text: "one", Usage: usage}, {Text: "two", Usage: usage}, {Text: "three", Usage: usage}, {Text: "four", Usage: usage}}
	fake := model.NewFake(script)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", t.TempDir()
	cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "machine-test", "memory", 30*time.Second
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	_, task := seedAgentAndTask(t, srv, "do it")
	project := t.TempDir()
	missing := filepath.Join(project, "missing")
	task.Metadata = map[string]string{ProjectDirKey: project, core.MetaDescribe: "true", "await_background_agents": "true", "plugin_dirs": missing,
		"mcp_config": `{"bad":{"type":"carrier-pigeon"},"off":{"command":"x","disabled":true}}`}
	ctx := context.Background()
	if err := srv.Store.UpdateTask(ctx, task, task.Version); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, task.ID)
	// The task has ended a moment before its last event is stored.
	var events []*core.Event
	waitFor(t, "task.completed", func() bool {
		srv.executor.flushEvents(task.ID)
		var err error
		if events, err = srv.Store.ListEvents(ctx, task.ID, 0, 0); err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(events, func(ev *core.Event) bool { return ev.Type == "task.completed" })
	})
	var about struct {
		Tools, Agents, Skills []string
		Style                 string              `json:"output_style"`
		Commands              []string            `json:"slash_commands"`
		Servers               []map[string]string `json:"mcp_servers"`
		Skipped               []map[string]string `json:"mcp_server_errors"`
		Plugins               []map[string]string
		PluginErrors          []map[string]string `json:"plugin_errors"`
	}
	var end struct {
		Models []core.SpendingGroup `json:"model_usage"`
		Input  int64                `json:"input_tokens"`
		Read   int64                `json:"cache_read_tokens"`
		Write  int64                `json:"cache_write_tokens"`
		Stop   string               `json:"stop_reason"`
		First  int64                `json:"ttft_ms"`
	}
	refused := ""
	for _, ev := range events {
		into := func(v, to any) {
			raw, _ := json.Marshal(v)
			if err := json.Unmarshal(raw, to); err != nil {
				t.Fatal(err)
			}
		}
		switch ev.Type {
		case "task.started":
			into(ev.Data["about"], &about)
		case "tool.end":
			if s, _ := ev.Data["refused"].(string); s != "" {
				refused += ev.Data["tool"].(string) + ": " + s
			}
		case "task.completed":
			into(ev.Data, &end)
		}
	}
	if !slices.Contains(about.Tools, "bash") || !slices.Contains(about.Commands, "code-review") || !slices.Contains(about.Agents, "looker") {
		t.Errorf("tools %v, commands %v, agents %v", about.Tools, about.Commands, about.Agents)
	}
	if !slices.Contains(about.Skills, "code-review") || about.Style != "default" { // card #P38
		t.Errorf("skills %v, style %q", about.Skills, about.Style)
	}
	if len(about.Servers) != 1 || about.Servers[0]["name"] != "off" || about.Servers[0]["status"] != "disabled" ||
		len(about.Skipped) != 1 || about.Skipped[0]["name"] != "bad" || about.Skipped[0]["type"] != "invalid_config" || about.Skipped[0]["message"] == "" {
		t.Errorf("servers %v, skipped %v", about.Servers, about.Skipped)
	}
	if about.Plugins == nil || len(about.PluginErrors) != 1 || about.PluginErrors[0]["plugin"] != "inline[0]" || about.PluginErrors[0]["path"] != missing || about.PluginErrors[0]["type"] != "path-not-found" {
		t.Errorf("plugins %v, errors %v", about.Plugins, about.PluginErrors)
	}
	if want := `bash: Permission to use bash has been denied by the rule`; len(refused) < len(want) || refused[:len(want)] != want {
		t.Errorf("refused %q", refused)
	}
	// One request is the subagent's, the others are the turn's own.
	own := int64(len(fake.Requests()) - 1)
	if own < 3 || end.Input != own*1000 || end.Read != own*10 || end.Write != own*20 || end.Stop != "end_turn" || end.First < 1 {
		t.Fatalf("end %+v", end)
	}
	var in int64
	for _, g := range end.Models {
		if g.Name != "fake-1" || g.CostUSD == nil || g.ContextWindow != 0 || g.MaxOutputTokens != config.DefaultMaxOutputTokens { // nobody knows its window
			t.Errorf("model %+v", g)
		}
		in += g.InputTokens
	}
	if in != (own+1)*1000 {
		t.Errorf("the models read %d tokens, want the subagent's too", in)
	}
}
