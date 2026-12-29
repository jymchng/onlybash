package runtime

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/rulecheck"
)

// reaches reports whether a deny or ask rule does anything: to one of the
// calls the rules are asked about, or, for deny, to a tool on the list.
func reaches(list, rule string) bool {
	calls := map[string][]string{
		"bash": {"rm x", "a", "git push o; ls"}, unsandboxedAction: {"rm x", "a", "git push o; ls"},
		"web_search": {"q", " "}, "web_fetch": {"https://example.com/x"}, "auto_memory": {"/m"},
		"read": {"/p/x", "/p/ "}, viewImageName: {"/p/x", "/p/ "}, "edit": {"/p/x", "/p/ "}, "write": {"/p/x", "/p/ "},
		"mcp__gh__get": {"{}"},
	}
	r := &PermissionRules{Ask: []string{rule}}
	if list == "deny" {
		r = &PermissionRules{Deny: []string{rule}}
		for name := range builtinNames {
			if r.removes(name) != "" {
				return true
			}
		}
	}
	// A session is asked about by the tool's name, never by a detail.
	if got, _ := r.decide(spawnToolName, "", "/p"); got != ruleNone && !strings.Contains(rule, "(") {
		return true
	}
	for tool, details := range calls {
		for _, d := range details {
			if got, _ := r.decide(tool, d, "/p"); got != ruleNone {
				return true
			}
		}
	}
	return false
}

// rulecheck has its own list of names. Whatever it calls dead must be dead
// here, in every spelling, and what it suggests must work.
func TestDeadRulesAreDead(t *testing.T) {
	names := []string{"Bahs", "Bash)", "*", "Agent", "MultiEdit", "BashOutput", "KillShell", "AskUserQuestion", "ExitPlanMode",
		"WebFetch", "WebSearch", "TodoWrite", "BashUnsandboxed", "Bash_Unsandboxed", "SendMessage", "mcp__gh", "mcp__gh__get", "mcp__*", "Grep"}
	for name := range builtinNames {
		names = append(names, name, strings.ReplaceAll(name, "_", ""), strings.ReplaceAll(name, "_", "-"), name+"x", name[1:])
	}
	dead := 0
	for _, name := range names {
		for _, n := range []string{name, strings.ToLower(name), strings.ToUpper(name), strings.ToUpper(name[:1]) + name[1:], " " + name + " "} {
			for _, spec := range []string{"", "(", "()", "(*)", "( )", "(:*)", "( rm *)", "(rm *)", "(rm *", "(rm x)", "(rm:*)", "(x)", "(*x)", "(**)", "(domain:example.com)"} {
				for _, list := range []string{"deny", "ask"} {
					why := rulecheck.Check(list, n+spec)
					if why == "" {
						continue
					}
					dead++
					if reaches(list, n+spec) {
						t.Errorf("%s %q works, but: %s", list, n+spec, why)
					}
					if _, instead, ok := strings.Cut(why, "Did you mean "); ok {
						instead = strings.TrimSuffix(instead, "?")
						if again := rulecheck.Check(list, instead); again != "" || !strings.Contains(instead, "(") && !reaches(list, instead) {
							t.Errorf("%s %q: the suggestion %q does nothing", list, n+spec, instead)
						}
					}
				}
			}
		}
	}
	if dead == 0 {
		t.Error("nothing was dead")
	}
	for name := range builtinNames {
		if why := rulecheck.Check("deny", name); why != "" {
			t.Errorf("%s: %s", name, why)
		}
	}
}

// Odd spellings, as card #150 left them.
func TestWhatOddRulesMatch(t *testing.T) {
	for rule, want := range map[string][2]bool{ // deny, ask
		"Bahs": {}, "bash": {true, true}, "BASH": {true, true}, "Bash()": {true, true}, "Bash( )": {}, "Bash(:*)": {},
		"Bash( rm *)": {}, "Bash(rm *": {true, true}, "Bash(": {true, true}, "Bash)": {}, "websearch": {true, true}, "Web_Search": {true, true},
		"todowrite": {true, false}, "TodoWrite": {true, false}, "Task": {true, false}, "Agent": {true, false}, "Task(x)": {}, "*": {true, true}, "Web*": {true, true}, "Wob*": {},
		"bashunsandboxed": {true, true}, "bash_unsandboxed": {true, true}, "BashUnsandboxed()": {true, true}, "mcp__gh": {true, true}, "mcp__hg": {},
	} {
		if got := [2]bool{reaches("deny", rule), reaches("ask", rule)}; got != want {
			t.Errorf("%s: %v, want %v", rule, got, want)
		}
	}
}
