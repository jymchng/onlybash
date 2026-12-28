package hooks

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// The output fields of code.claude.com, hooks, read 2026-12-28.
func TestLaterAnswers(t *testing.T) {
	ask := func(verdict string) string {
		return `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":` + verdict + `}}`
	}
	for name, c := range map[string]struct {
		event, tool, out string
		want             func(answer) bool
	}{
		"other input": {PermissionRequest, "bash", ask(`{"behavior":"allow","updatedInput":{"command":"ls","timeout":2000}}`), func(a answer) bool {
			return a.decision == Allow && string(a.input) == `{"command":"ls","timeout_seconds":2}` && len(a.ignored) == 0
		}},
		"permissions": {PermissionRequest, "bash", ask(`{"behavior":"allow","updatedPermissions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"npm test"},{"toolName":"Bash","ruleContent":"*"}],"behavior":"allow","destination":"session"},{"type":"setMode","mode":"plan","destination":"session"}]}`), func(a answer) bool {
			return len(a.updates) == 2 && a.updates[0].Rules[0].Text() == "Bash(npm test)" && a.updates[0].Rules[1].Text() == "Bash" && a.updates[1].Mode == "plan" && len(a.ignored) == 0
		}},
		"only with allow": {PermissionRequest, "bash", ask(`{"behavior":"deny","updatedInput":{"command":"ls"},"updatedPermissions":[{"type":"setMode","mode":"plan"}]}`), func(a answer) bool {
			return a.decision == Block && a.input == nil && a.updates == nil && len(a.ignored) == 2
		}},
		"MCP output": {PostToolUse, "mcp__x__y", `{"hookSpecificOutput":{"hookEventName":"PostToolUse","updatedMCPToolOutput":"short"}}`, func(a answer) bool {
			return string(a.output) == `"short"` && len(a.ignored) == 0
		}},
		"the newer one wins": {PostToolUse, "mcp__x__y", `{"hookSpecificOutput":{"hookEventName":"PostToolUse","updatedMCPToolOutput":"a","updatedToolOutput":"b"}}`, func(a answer) bool {
			return string(a.output) == `"b"` && len(a.ignored) == 0
		}},
		"not for bash": {PostToolUse, "bash", `{"hookSpecificOutput":{"hookEventName":"PostToolUse","updatedMCPToolOutput":"short"}}`, func(a answer) bool {
			return a.output == nil && slices.Equal(a.ignored, []string{"hookSpecificOutput.updatedMCPToolOutput"})
		}},
		"title": {UserPromptSubmit, "", `{"decision":"block","reason":"no","hookSpecificOutput":{"hookEventName":"UserPromptSubmit","sessionTitle":"auth","suppressOriginalPrompt":true}}`, func(a answer) bool {
			return a.title == "auth" && a.decision == Block && a.reason == "no" && len(a.ignored) == 0
		}},
	} {
		a, err := readAnswer(c.event, c.tool, c.out)
		if err != nil || !c.want(a) {
			t.Errorf("%s: %+v %v", name, a, err)
		}
	}
	for _, bad := range []string{ask(`{"behavior":"allow","updatedInput":"ls"}`), ask(`{"behavior":"allow","updatedPermissions":{"type":"setMode"}}`)} {
		if _, err := readAnswer(PermissionRequest, "bash", bad); err == nil {
			t.Errorf("read: %s", bad)
		}
	}
}

// A hook that refuses wins, and then nothing changes the permissions.
func TestUpdatesNeedAnAllow(t *testing.T) {
	up := []Update{{Type: "setMode", Mode: "plan"}}
	if out := combine([]result{{decision: Allow, updates: up}, {decision: Block, reason: "no"}}); out.Updates != nil {
		t.Errorf("%+v", out)
	}
	if out := combine([]result{{decision: Allow, updates: up}, {}}); !reflect.DeepEqual(out.Updates, up) {
		t.Errorf("%+v", out)
	}
}

func TestPromptHookHearsTheTitle(t *testing.T) {
	for title, want := range map[string]any{"auth": "auth", "": nil} {
		var doc map[string]any
		if err := json.Unmarshal((&Runner{}).document(Request{Event: UserPromptSubmit, SessionTitle: title}), &doc); err != nil || doc["session_title"] != want {
			t.Errorf("%q: %v %v", title, doc["session_title"], err)
		}
	}
}
