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
		{"deny", "webfetch", "Did you mean WebFetch?"},
		{"deny", "webfetch(domain:x.com)", "Did you mean WebFetch(domain:x.com)?"},
		{"ask", "Web-Search", "Did you mean WebSearch?"},
		{"deny", "todowrite", "Did you mean TodoWrite?"},
		{"deny", "bashunsandboxed", "Did you mean BashUnsandboxed?"},
		{"deny", "bash_unsandboxed(git *)", "Did you mean BashUnsandboxed(git *)?"},
		{"deny", "BashUnsandbox", "Did you mean BashUnsandboxed?"},
		{"deny", "Agent", "Did you mean Task?"},
		{"deny", "MultiEdit(x.go)", "Did you mean Edit(x.go)?"},
		{"deny", "KillShell", "Did you mean kill_shell?"},
		{"deny", "Bash( )", "matches no command, so it refuses nothing. Did you mean Bash?"},
		{"deny", "bash(:*)", "matches no command, so it refuses nothing. Did you mean Bash?"},
		{"ask", "BashUnsandboxed( git *)", "matches no command, so it never asks. Did you mean BashUnsandboxed(git *)?"},
	} {
		if got := Check(c.list, c.rule); !strings.HasSuffix(got, c.want) {
			t.Errorf("%s %s: %q, want %q", c.list, c.rule, got, c.want)
		}
	}
	// Dead, but no spelling to offer: none is near, or it would be as dead.
	for _, c := range [][2]string{{"deny", "*"}, {"deny", "Web*"}, {"deny", "Frobnicate"}, {"ask", "Taks"}, {"deny", "Taks(x)"}, {"deny", "(x)"}} {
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
		"TodoWrite", "Task", "Task(Explore)", "Skill(deploy)", "send_message",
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
