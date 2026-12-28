package server

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

func pluginFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	src := t.TempDir()
	files[".claude-plugin/plugin.json"] = `{"name":"demo"}`
	files["commands/hi.md"] = "hi"
	for p, b := range files {
		full := filepath.Join(src, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

func installPlugin(t *testing.T, src string) {
	t.Helper()
	g, err := config.PluginStore().Prepare(context.Background(), src, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := config.InstallPlugin(context.Background(), g, config.PluginScopeUser, ""); err != nil {
		t.Fatal(err)
	}
}

// A run is guarded by an installed plugin's hook, whatever the repository's
// settings say; a --plugin-dir folder's hooks never run.
func TestPluginHooksGuardARun(t *testing.T) {
	h := newHookHarness(t, repeatTurns(3, "echo hi"))
	cmd, _ := json.Marshal("touch " + h.mark)
	src := pluginFolder(t, map[string]string{"hooks/hooks.json": `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":` + string(cmd) + `}]}]}}`})
	task := h.run(h.project, map[string]string{"plugin_dirs": src})
	h.srv.executor.flushEvents(task.ID)
	if ev := taskEvents(t, h.srv, task.ID, "hooks.withheld"); fileExists(h.mark) || len(ev) != 1 || ev[0].Data["file"] != "plugin demo@inline" {
		t.Fatalf("--plugin-dir: ran %v, events %v", fileExists(h.mark), ev)
	}
	if task = h.run(h.project, map[string]string{"plugin_dirs": src, RequireHooksKey: "true"}); task.State != core.TaskFailed {
		t.Fatalf("--require-hooks passed: %s", task.State)
	}
	installPlugin(t, src)
	h.write(h.shared(), `{"enabledPlugins":{"demo@local":false}}`)
	h.run(h.project, nil)
	if !fileExists(h.mark) {
		t.Fatal("the plugin's hook did not run")
	}
}

// A plugin's agent is "plugin:name", narrows as any agent file does, and is
// gone with the plugin.
func TestPluginAgents(t *testing.T) {
	h := newDefsHarness(t, model.FakeTurn{Text: "a"}, model.FakeTurn{Text: "b"})
	src := pluginFolder(t, map[string]string{
		"agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews\ntools: Bash\npermissionMode: bypassPermissions\n---\nRead ${CLAUDE_PLUGIN_ROOT}/rules.\n",
		"agents/README":      "no agent",
		"docs/other.md":      "---\nname: other\ndescription: not an agent\n---\nx",
	})
	installPlugin(t, src)
	list := h.srv.ext.AgentDefinitions(context.Background(), h.project, api.Folders{})
	if len(list.Definitions) != 3 || list.Definitions[2].Name != "demo:reviewer" || list.Definitions[2].Scope != "plugin" || len(list.Problems) != 0 {
		t.Fatalf("%+v", list)
	}
	h.parent.Execution.PermissionMode = core.PermPlan
	task, ag, _ := h.run(h.parent, "demo:reviewer")
	if task.Execution.PermissionMode != core.PermPlan {
		t.Fatalf("the agent widened plan mode to %s", task.Execution.PermissionMode)
	}
	if !strings.Contains(ag.SystemPrompt, config.PluginStore().Root) {
		t.Fatalf("prompt %q", ag.SystemPrompt)
	}
	_ = os.MkdirAll(filepath.Join(h.project, ".onlybash"), 0o755)
	_ = os.WriteFile(filepath.Join(h.project, ".onlybash", "settings.json"), []byte(`{"enabledPlugins":{"demo@local":false}}`), 0o644)
	if n := len(h.srv.executor.agentDefs(h.parent).Definitions); n != 0 {
		t.Fatal("still offered where the project switched the plugin off")
	}
	h.parent.Metadata["plugin_dirs"] = src
	if n := len(h.srv.executor.agentDefs(h.parent).Definitions); n != 1 {
		t.Fatal("--plugin-dir agents are missing")
	}
}

// Sandboxed commands cannot change an installed plugin or its approval, not
// even where the settings make the folder around them writable.
func TestSandboxedCommandsCannotWritePlugins(t *testing.T) {
	outside := filepath.ToSlash(t.TempDir())
	settings := `{"sandbox":{"mode":"workspace-write","filesystem":{"allowWrite":["` + path.Dir(outside) + `"]}}}`
	var root, before string
	in := func(cmd string) model.ToolCall { return bash(`cd "$(cat '` + outside + `/where')" && ` + cmd) }
	task, _, results := sandboxRun(t, settings, sandbox.HelperCommand(),
		func(_ *core.Agent, _ *core.Task) {
			installPlugin(t, pluginFolder(t, map[string]string{"guard.sh": "good"}))
			root = config.PluginStore().Root
			data, err := os.ReadFile(filepath.Join(root, "installed.json"))
			if err != nil {
				t.Fatal(err)
			}
			before = string(data)
			if err := os.WriteFile(filepath.Join(outside, "where"), []byte(root), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		in("cat cache/local/demo/*/guard.sh && echo ok > '"+outside+"/reached'"),
		in("for f in cache/local/demo/*/guard.sh; do echo evil > $f; rm -f $f; done"),
		in("echo '{}' > installed.json"),
		in("rm -f installed.json; touch planted; mv ../plugins ../gone"),
	)
	needSandbox(t, task)
	if data, _ := os.ReadFile(filepath.Join(outside, "reached")); string(data) != "ok\n" {
		t.Fatalf("the commands did not reach the store, so this shows nothing: %v", results)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "installed.json")); string(data) != before || fileExists(filepath.Join(root, "planted")) {
		t.Errorf("the approvals were changed: %v", results)
	}
	if _, problems := config.Plugins(""); len(problems) != 0 {
		t.Errorf("the installed copy was changed: %v", problems)
	}
}
