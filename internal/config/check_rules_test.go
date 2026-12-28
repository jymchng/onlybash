package config

import (
	"strings"
	"testing"
)

// A rule that is neither Tool nor Tool(content) is about no call, and a deny
// rule that does nothing must be told: code.claude.com, settings, "Invalid
// permission rule", read 2026-12-28.
func TestCheckPermissionRules(t *testing.T) {
	for rule, bad := range map[string]bool{
		"Bash": false, "Bash(ls)": false, "Bash(git log (all))": false, "Read(./a (1).txt)": false, "mcp__docs__*": false, "": true,
		"Bash(ls) x": true, "Bash(rm *": true, "Bash)": true, "(ls)": true,
	} {
		for key, p := range map[string]*PermissionSettings{"allow": {Allow: []string{rule}}, "ask": {Ask: []string{rule}}, "deny": {Deny: []string{rule}}} {
			found := (&Settings{Permissions: p}).Check()
			if (len(found) == 1) != bad || bad && !strings.HasPrefix(found[0].Error(), "permissions."+key+": ") {
				t.Errorf("%s %q: %v", key, rule, found)
			}
		}
	}
}
