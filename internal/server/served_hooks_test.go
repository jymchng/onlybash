package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
)

// The hooks for bash hold for `onlybash mcp serve` as in a conversation. One
// that cannot run there refuses the command: nobody would see that it did not.
func TestServedBashRunsHooks(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the test hooks are shell scripts")
	}
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	guard := filepath.Join(home, "guard.sh")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	decide := func(decision string) {
		t.Helper()
		for _, src := range hooks.Load(dir, nil).Sources {
			if err := hooks.Decide(src, decision); err != nil {
				t.Fatal(err)
			}
		}
	}
	bash, end := BashFor(&config.Config{DataDir: home}, dir)
	defer end()
	ran := filepath.Join(dir, "ran")
	call := func(command string) string {
		t.Helper()
		_ = os.Remove(ran)
		args, _ := json.Marshal(map[string]string{"command": command})
		text, _ := bash(context.Background(), args)
		return text
	}
	command := func(event, line string) string {
		b, _ := json.Marshal(line)
		return `{"hooks":{"` + event + `":[{"matcher":"Bash","hooks":[{"type":"command","command":` + string(b) + `}]}]}}`
	}
	settings := filepath.Join(home, "settings.json")
	const run = "touch ran && echo done"
	for _, c := range []struct {
		name, settings, script, decision, want string
		refused                                bool
	}{
		{"a guard", command("PreToolUse", guard), `grep -q '"tool_name":"Bash"' && { echo not today >&2; exit 2; }`, hooks.Approved, "not today", true},
		{"no objection", command("PreToolUse", guard), `exit 0`, hooks.Approved, "done", false},
		{"fails as in a conversation", command("PreToolUse", guard), `exit 1`, hooks.Approved, "done", false},
		{"asks", command("PreToolUse", guard), `echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask"}}'`, hooks.Approved, "nobody can be asked", true},
		{"changes the command", command("PreToolUse", guard), `echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","updatedInput":{"command":"echo another"}}}'`, hooks.Approved, "another", true},
		{"adds to the result", command("PostToolUse", guard), `echo '{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"run the linter"}}'`, hooks.Approved, "run the linter", false},
		{"replaces the result", command("PostToolUse", guard), `echo '{"hookSpecificOutput":{"hookEventName":"PostToolUse","updatedToolOutput":{"stdout":"[hidden]"}}}'`, hooks.Approved, "[hidden]", false},
		{"denied by the person", command("PreToolUse", guard), `exit 2`, hooks.Denied, "done", false},
		{"not approved", command("PreToolUse", guard), `exit 2`, "", "not approved", true},
		{"not approved, after the command", command("PostToolUse", guard), `exit 0`, "", "not approved", true},
		{"for another tool", strings.Replace(command("PreToolUse", guard), "Bash", "WebFetch", 1), `exit 2`, "", "done", false},
		{"program gone", command("PreToolUse", "no-such-guard"), ``, hooks.Approved, "no-such-guard", true},
		{"needs a model", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"prompt","prompt":"Is it safe?"}]}]}}`, ``, hooks.Approved, "needs a model", true},
		{"needs a server", `{"hooks":{"PostToolUse":[{"hooks":[{"type":"mcp_tool","server":"s","tool":"t"}]}]}}`, ``, hooks.Approved, "MCP server", true},
		{"unknown kind", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"agent","prompt":"x"}]}]}}`, ``, hooks.Approved, "agent", true},
		{"only for some commands", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"prompt","prompt":"x","if":"Bash(git push *)"}]}]}}`, ``, hooks.Approved, "done", false},
		{"switched off", strings.Replace(command("PreToolUse", guard), "{", `{"disableAllHooks":true,`, 1), `exit 2`, "", "done", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			_ = os.Remove(filepath.Join(home, hooks.StoreFile))
			write(guard, "#!/bin/sh\n"+c.script+"\n")
			write(settings, c.settings)
			if c.decision != "" {
				decide(c.decision)
			}
			got := call(run)
			if !strings.Contains(got, c.want) || !json.Valid([]byte(got)) || fileExists(ran) == c.refused {
				t.Errorf("ran %v: %s", fileExists(ran), got)
			}
		})
	}
	// A script that changed since it was approved is not run.
	write(guard, "#!/bin/sh\nexit 0\n")
	write(settings, command("PreToolUse", guard))
	decide(hooks.Approved)
	if got := call(run); !fileExists(ran) {
		t.Fatal(got)
	}
	write(guard, "#!/bin/sh\nexit 0 # other\n")
	if got := call(run); fileExists(ran) || !strings.Contains(got, "changed") {
		t.Errorf("a changed script: %s", got)
	}
}
