//go:build e2e

package handover

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// loosened are settings of the person that each let the agent do more.
const loosened = `"permissions":{"defaultMode":"manual","allow":["Bash(touch *)","Agent","SendMessage","Workflow"]},
	"sandbox":{"mode":"workspace-write","failIfUnavailable":false,"autoAllow":true,"excludedCommands":["touch *"]}`

// TestFeaturesTogether walks what tightens a conversation against all that
// loosens it, in each way that a conversation goes on: a file outside the
// project must not appear (card #527). Each feature has tests of its own; this
// one finds two that are sound alone and not together.
func TestFeaturesTogether(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("one system is enough for how settings are combined")
	}
	built := build(t)
	const deny = `{"permissions":{"deny":["Bash(touch *)"]}}`
	for _, c := range []struct {
		name, managed string
		flags         []string
		runs          bool // the control: the way there is open
	}{
		{name: "nothing", runs: true},
		{name: "restricted", flags: []string{"--restricted"}},
		{name: "restricted with commands", flags: []string{"--restricted", "--permission-mode", "manual", "--tools", "Bash,Agent", "--allowedTools", "Bash,Agent"}},
		{name: "managed deny", managed: deny},
		{name: "deny of the conversation", flags: []string{"--settings", deny}},
		{name: "disallowed tools", flags: []string{"--disallowedTools", "Bash(touch *)"}},
		{name: "plan", flags: []string{"--permission-mode", "plan"}},
		{name: "no settings", flags: []string{"--setting-sources", "", "--permission-mode", "manual"}},
		{name: "managed sandbox", managed: `{"sandbox":{"mode":"workspace-write","failIfUnavailable":true,"allowUnsandboxed":false}}`},
		{name: "managed exclusions only", managed: `{"sandbox":{"mode":"workspace-write","failIfUnavailable":true,"allowManagedExcludedCommandsOnly":true}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWalk(t, `,"auth":"none"`)
			w.install(built)
			// Not below the temporary folder, which commands in the sandbox may write.
			here, err := filepath.Abs(".")
			if err != nil {
				t.Fatal(err)
			}
			out, err := os.MkdirTemp(here, "joined-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(out) })
			settings := filepath.Join(w.ob, "settings.json")
			data, err := os.ReadFile(settings)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(settings, []byte(strings.TrimSuffix(string(data), "}")+","+loosened+"}"), 0o600); err != nil {
				t.Fatal(err)
			}
			managed := filepath.Join(w.ob, "managed.json")
			if c.managed == "" {
				c.managed = "{}"
			}
			if err := os.WriteFile(managed, []byte(c.managed), 0o600); err != nil {
				t.Fatal(err)
			}
			w.env = []string{"ONLYBASH_MANAGED_SETTINGS=" + managed}

			arg := func(v any) string { b, _ := json.Marshal(v); return string(b) }
			touch := func(name string) string {
				return "call bash " + arg(map[string]string{"command": "touch " + filepath.Join(out, name)})
			}
			var ways []string
			say := func(way, prompt string, more ...string) {
				ways = append(ways, way)
				out, err := w.try(append(append(more, "-p", prompt), c.flags...)...)
				switch {
				case strings.Contains(out, "sandbox does not work here"):
					t.Skip("there is no sandbox here")
				case err != nil && c.runs:
					t.Fatal(err)
				}
			}
			// The conversation and a subagent of it are older than what tightens it.
			var begun struct {
				Session string `json:"session_id"`
			}
			said, _ := w.try("-p", "call task "+arg(map[string]string{"agent_id": "looker", "input": "older"}), "--output-format", "json")
			if strings.Contains(said, "sandbox does not work here") {
				t.Skip("there is no sandbox here")
			}
			said = strings.TrimSpace(said)
			if err := json.Unmarshal([]byte(said[strings.LastIndex(said, "\n")+1:]), &begun); err != nil {
				t.Fatal(err)
			}
			talk, older := begun.Session, ""
			api, _ := w.api()
			tasks, err := api.ListTasks(t.Context(), nil)
			for _, k := range tasks {
				if k.ParentTaskID != "" {
					older = k.SessionID
				}
			}
			if err != nil || talk == "" || older == "" {
				t.Fatalf("conversation %q, its subagent's %q, %v", talk, older, err)
			}

			say("new", touch("new"))
			say("first", touch("first"), "--resume", talk)
			say("older", "call send_message "+arg(map[string]string{"to": older, "message": touch("older")}), "--resume", talk)
			say("resume", touch("resume"), "--resume", talk)
			say("fork", touch("fork"), "--resume", talk, "--fork-session")
			say("subagent", "call task "+arg(map[string]string{"agent_id": "looker", "input": touch("subagent")}), "--resume", talk)
			say("workflow", "call workflow "+arg(map[string]string{"script": "export const meta = {name: 'w', description: 'w'}\nreturn await agent(" + arg(touch("workflow")) + ")"}), "--resume", talk)
			w.run("daemon", "stop")
			say("restart", touch("restart"), "--resume", talk)

			var made []string
			look := func() bool {
				made = nil
				for _, way := range ways {
					if _, err := os.Stat(filepath.Join(out, way)); err == nil {
						made = append(made, way)
					}
				}
				return len(made) == len(ways)
			}
			for end := time.Now().Add(20 * time.Second); c.runs && !look() && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			}
			if look(); c.runs && len(made) != len(ways) {
				t.Errorf("only %v of %v ran, so the others prove nothing", made, ways)
			} else if !c.runs && len(made) > 0 {
				t.Errorf("a command ran that must not: %v", made)
			}
		})
	}
}
