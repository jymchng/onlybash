package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card P32, end to end: maxEffortLevel holds for --effort, for a skill's
// effort and for a subagent's, wherever that comes from. Without a limit each
// of them arrives, so the test sees what it is about.
func TestMaxEffortLevelHolds(t *testing.T) {
	for name, level := range map[string][2]string{"known": {"max", "high"}, "their own": {"turbo", "warp"}} {
		t.Run(name, func(t *testing.T) {
			maxEffortLevelHolds(t, `{"maxEffortLevel":"low"}`, level[0], level[1], "low low low low low")
		})
		t.Run(name+", no limit", func(t *testing.T) {
			maxEffortLevelHolds(t, `{}`, level[0], level[1], strings.Join([]string{level[0], level[1], level[1], level[0], level[0]}, " "))
		})
	}
}

func maxEffortLevelHolds(t *testing.T, settings, chosen, inFiles, want string) {
	var asked []string
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if len(req.Tools) == 0 { // the title's
			return answer("ok"), nil
		}
		asked = append(asked, req.Effort)
		return answer("ok"), nil
	})
	writeSettings(t, config.Home(), settings)
	dir := filepath.Join(config.Home(), "skills", "probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\neffort: "+inFiles+"\n---\nDo it"), 0o600); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".claude", "agents", "scout.md"), []byte("---\nname: scout\ndescription: d\neffort: "+inFiles+"\n---\nLook."), 0o600); err != nil {
		t.Fatal(err)
	}
	md := map[string]string{ProjectDirKey: project, "effort": chosen}
	parent := waitTask(t, w.srv, w.mustSubmit("", "hello", md))
	waitTask(t, w.srv, w.mustSubmit(parent.SessionID, "/probe", md))
	d := &delegator{exec: w.srv.executor, parent: parent}
	if _, err := d.Delegate(t.Context(), "scout", "work"); err != nil {
		t.Fatal(err)
	}
	// The variable for subagents, and what the call says.
	if err := os.WriteFile(filepath.Join(project, ".claude", "agents", "plain.md"), []byte("---\nname: plain\ndescription: d\n---\nLook."), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ONLYBASH_SUBAGENT_EFFORT", chosen)
	for _, opts := range []runtime.DelegationOptions{{}, {Effort: chosen}} {
		if _, err := d.Delegate(runtime.WithDelegationOptions(t.Context(), opts), "plain", "work"); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(asked, " "); got != want {
		t.Errorf("effort of the requests: %q, want %q", got, want)
	}
}

// A denied server is not started, wherever it comes from.
func TestDeniedServerIsNotStarted(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	managed := filepath.Join(t.TempDir(), "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	started := filepath.Join(t.TempDir(), "started")
	server := `{"command":"touch","args":["` + filepath.ToSlash(started) + `"]}`
	if err := os.WriteFile(managed, []byte(`{"deniedMcpServers":[{"serverName":"given"},{"serverName":"plugin:kit:tool"},{"serverName":"tool"},{"serverName":"mine"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeSettings(t, config.Home(), `{"mcpServers":{"mine":`+server+`}}`)
	kit := filepath.Join(t.TempDir(), "kit")
	for name, text := range map[string]string{".claude-plugin/plugin.json": `{"name":"kit"}`, ".mcp.json": `{"mcpServers":{"tool":` + server + `}}`} {
		p := filepath.Join(kit, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	x := newExtensions("test", true)
	defer x.close()
	_, tools, list, _ := x.forRun(t.Context(), t.TempDir(), map[string]string{"mcp_config": `{"given":` + server + `}`, "plugin_dirs": kit})
	if len(tools) != 0 || len(list) != 3 {
		t.Fatalf("%d tools, servers %+v", len(tools), list)
	}
	for _, s := range list {
		if s.State != mcp.StateBlocked || !strings.Contains(s.Error, "deniedMcpServers in "+managed) {
			t.Errorf("%s: %s %q", s.Name, s.State, s.Error)
		}
	}
	if _, err := os.Stat(started); err == nil {
		t.Error("a denied server was started")
	}
}

func TestManagedRulesLeaveOutAllowedTools(t *testing.T) {
	task := &core.Task{Metadata: map[string]string{"allowed_tools": "Bash(a)", "disallowed_tools": "Bash(b)"}}
	r := taskPermissionRules(task, &config.PermissionSettings{ManagedRulesOnly: true, Allow: []string{"Bash(m)"}})
	if strings.Join(r.Allow, " ") != "Bash(m)" || strings.Join(r.Deny, " ") != "Bash(b)" {
		t.Errorf("%+v", r)
	}
}
