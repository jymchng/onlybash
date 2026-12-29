package rulecheck

import (
	"strings"
	"testing"
)

func TestCheckNamesTheLikelyRule(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ list, rule, want string }{
		{"deny", "Bahs", "matches no tool, so it refuses nothing. Did you mean Bash?"},
		{"ask", "Bahs(rm *)", "matches no tool, so it never asks. Did you mean Bash(rm *)?"},
		{"deny", "Bahs( rm *)", "Did you mean Bash(rm *)?"},
		{"deny", "Bahs(:*)", "Did you mean Bash?"},
		{"deny", "Bash)", "matches no tool, so it refuses nothing. Did you mean Bash?"},
		{"ask", "Web-Search", "Did you mean WebSearch?"},
		{"deny", "BashUnsandbox", "Did you mean BashUnsandboxed?"},
		{"deny", "MultiEdit(x.go)", "Did you mean Edit(x.go)?"},
		{"deny", "KillBash", "Did you mean kill_shell?"},
		{"deny", "Bash( )", "matches no command, so it refuses nothing. Did you mean Bash?"},
		{"deny", "bash(:*)", "matches no command, so it refuses nothing. Did you mean Bash?"},
		{"ask", "BashUnsandboxed( git *)", "matches no command, so it never asks. Did you mean BashUnsandboxed(git *)?"},
	} {
		if got := Check(c.list, c.rule); !strings.HasSuffix(got, c.want) {
			t.Errorf("%s %s: %q, want %q", c.list, c.rule, got, c.want)
		}
	}
	// Dead, but no spelling to offer: none is near, or it would be as dead.
	for _, c := range [][2]string{{"deny", "Frobnicate"}, {"ask", "Taks"}, {"deny", "Taks(x)"}, {"deny", "(x)"}} {
		if got := Check(c[0], c[1]); !strings.HasPrefix(got, "matches no tool") || strings.Contains(got, "Did you mean") {
			t.Errorf("%s %s: %q", c[0], c[1], got)
		}
	}
}

// A rule that works, or that is right elsewhere, is never complained about.
func TestCheckStaysSilent(t *testing.T) {
	t.Parallel()
	for _, rule := range []string{
		"Bash", "bash", "BASH", "Bash(rm *)", "Bash (rm *)", " Bash ", "Bash()", "Bash(", "Bash(*)", "Bash(rm *", "Bash(rm )", "Bash(rm:*)",
		"BashUnsandboxed", "BashUnsandboxed()", "Read( )", "edit", "Write(x)", "web_fetch", "Web_Fetch", "WebSearch",
		"TodoWrite", "webfetch", "bashunsandboxed", "Agent", "KillShell", "*", "Web*", "B*(x)", "Task", "Task(Explore)", "Skill(deploy)", "send_message",
		// MCP servers that are not connected, plugins' among them.
		"mcp__gh", "mcp__gh__get", "mcp__*", "mcp__plugin_x_y__z", "MCP__gh", "mcp__gh(x)",
		// Claude Code's tools that OnlyBash lacks.
		"Grep", "Glob", "LS", "NotebookEdit", "Grep(x)", "EnterPlanMode", "SlashCommand",
	} {
		for _, list := range []string{"deny", "ask"} {
			if got := Check(list, rule); got != "" {
				t.Errorf("%s %s: %q", list, rule, got)
			}
		}
	}
	// Claude Code's other name for a tool whose calls no ask rule reaches.
	for _, c := range [][2]string{{"ask", "Agent"}, {"deny", "Agent(Explore)"}, {"allow", "Bahs"}} {
		if got := Check(c[0], c[1]); got != "" {
			t.Errorf("%s %s: %q", c[0], c[1], got)
		}
	}
}

// Explain also says what a rule that is right in Claude Code cannot do here.
func TestExplain(t *testing.T) {
	t.Parallel()
	for rule, want := range map[string]string{
		"Grep": "does not have", "Edit": "use Edit(**)", "Write(*)": "use Edit(**)", "Read": "use Read(**)",
		"Bash(command:rm *)": "Use a rule like Bash(rm *)", "Agent(run_in_background:true)": "a parameter that rules do not match",
		"WebFetch(url:x)": "WebFetch(domain:host)", "TodoWrite(x)": "does not compare", "Bahs": "matches no tool",
	} {
		if got := Explain("deny", rule); !strings.Contains(got, want) || !strings.Contains(got, "it refuses nothing") {
			t.Errorf("%s: %q", rule, got)
		}
	}
	for rule, dead := range map[string]bool{"Read(!~/a)": true, "Read(!//a)": true, "Read(!a)": false} {
		if got := Explain("deny", rule); strings.Contains(got, "leaves nothing out") != dead {
			t.Errorf("%s: %q", rule, got)
		}
	}
	if got := Explain("ask", "TodoWrite"); !strings.Contains(got, "it never asks") {
		t.Errorf("ask TodoWrite: %q", got)
	}
	for _, rule := range []string{"Bash", "Bash(rm *)", "Bash(npm:*)", "Bash(run_in_background:true)", "Edit(**)", "Read(./.env)", "Skill", "Skill(deploy)",
		"Skill(plug:deploy)", "Agent", "Agent(Explore)", "Agent(isolation:worktree)", "Agent(model:opus)", "WebFetch(domain:x.org)", "mcp__gh__get(repo:x)", "*", "TodoWrite"} {
		if got := Explain("deny", rule); got != "" {
			t.Errorf("deny %s: %q", rule, got)
		}
	}
	if got := Explain("allow", "Grep"); got != "" {
		t.Errorf("allow: %q", got)
	}
}

// Each start of a session is asked about, so a rule for all of them counts.
func TestSpawnSessionRules(t *testing.T) {
	for _, list := range []string{"deny", "ask", "allow"} {
		if got := Explain(list, "spawn_session"); got != "" {
			t.Errorf("%s: %s", list, got)
		}
	}
	if got := Check("ask", "SpawnSession"); !strings.Contains(got, "Did you mean spawn_session?") {
		t.Errorf("another spelling: %q", got)
	}
}
