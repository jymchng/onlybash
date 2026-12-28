package runtime

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// The result of a command that met a closed path names the setting, and the
// path is listed for the person under the conversation. Another failure, and
// a command outside the sandbox, change nothing.
func TestNoteClosed(t *testing.T) {
	modes := NewModes()
	cfg := &Config{Session: &core.Session{ID: "ses_sub"}, Judge: &Judge{Conversation: "ses_main"}, Modes: modes, Sandbox: &SandboxInfo{Closed: []config.ClosedPath{
		{Path: "/home/me/Notes", Reason: "mine", File: "/home/me/.onlybash/settings.json"},
		{Path: "/home/me/Notes", Project: true, File: "/w/.onlybash/settings.json"},
	}}}
	e := &EngineImpl{}
	other := toolResult{Data: map[string]any{"exit_code": 1, "stderr": "cat: /etc/shadow: Permission denied"}}
	if e.noteClosed(cfg, &other, "/w"); other.Data["paths_closed"] != nil || len(modes.AutoBlocks("ses_main")) != 0 {
		t.Fatalf("%v", other.Data)
	}
	r := toolResult{Data: map[string]any{"exit_code": 1, "stderr": "cat: /home/me/Notes/a: Permission denied"}}
	e.noteClosed(cfg, &r, "/w")
	note, _ := r.Data["paths_closed"].(map[string]any)
	paths, _ := note["paths"].([]string)
	if len(paths) != 1 || paths[0] != "/home/me/Notes (sandbox.filesystem.ask in /home/me/.onlybash/settings.json)" {
		t.Errorf("the model is told %v", r.Data)
	}
	blocks := modes.AutoBlocks("ses_main")
	if len(blocks) != 1 || blocks[0].Tool != ToolPath || blocks[0].Why != "mine" || !strings.Contains(blocks[0].Reason, "settings.json closes this path") {
		t.Fatalf("listed: %+v", blocks)
	}
	if rule, once := modes.ClosedPathRule("ses_main", blocks[0].ID); rule != "Edit(//home/me/Notes/**)" || once {
		t.Errorf("rule %q %t", rule, once)
	}
}
