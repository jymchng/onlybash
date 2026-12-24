package runtime

import "testing"

// An allow rule covers a compound command only when it covers every part:
// its * must not swallow a separator or a command substitution.
func TestAllowRuleDoesNotCoverOtherCommands(t *testing.T) {
	r := &PermissionRules{Allow: []string{
		"Bash(git push *)", "Bash(npm run test:*)", "Bash(git commit *)",
		"Bash(cd web && npm run *)", "Bash(make a; make b)", "Bash(echo $(date))",
	}}
	for _, c := range []struct {
		cmd  string
		want ruleDecision
	}{
		{"git push origin main", ruleAllow},
		{"git push o; rm -rf x", ruleNone},
		{"git push o && rm -rf x", ruleNone},
		{"git push o | sh", ruleNone},
		{"git push o & rm -rf x", ruleNone},
		{"git push o\nrm -rf x", ruleNone},
		{"git push $(rm -rf x)", ruleNone},
		{"git push `rm -rf x`", ruleNone},
		{`git push "$(rm -rf x)"`, ruleNone},
		{"git push <(rm -rf x)", ruleNone},
		{"npm run test -- -v; rm -rf x", ruleNone},
		{"npm run test $(rm -rf x)", ruleNone},
		// Quoted separators are text, not commands.
		{`git commit -m "fix a; then b && c | d"`, ruleAllow},
		{"git commit -m 'one\n\ntwo'", ruleAllow},
		{"git commit -m '$(not run)'", ruleAllow},
		{`git commit -m "costs \$(5)"`, ruleAllow},
		{"git push origin main 2>&1", ruleAllow},
		{"git push origin main &>/dev/null", ruleAllow},
		{"git status && git push o && git log | head", ruleAllow},
		// Quoting that could hide a separator from the splitter.
		{`git commit -m $'\'' ; rm -rf x #'`, ruleNone},
		{"git push o # '\nrm -rf x # '", ruleNone},
		{"git commit -F - <<E\n'\nE\nrm -rf x #'", ruleNone},
		{`git commit -m \"; rm -rf x #\"`, ruleNone},
		{"git commit -m 'open; rm -rf x", ruleNone},
		{`git push o && awk '{print | "sh"}' f`, ruleNone},
		{"git push o &>/dev/null rm -rf x", ruleNone},
		{`git push o \>& rm -rf x`, ruleNone},
		// A rule that spells out a compound command still covers it.
		{"cd web && npm run build", ruleAllow},
		{"cd web && npm run build; rm -rf x", ruleNone},
		{"make a; make b", ruleAllow},
		{"echo $(date)", ruleAllow},
	} {
		if got, rule := r.decide("bash", c.cmd, "/proj"); got != c.want {
			t.Errorf("%q = %v (%q), want %v", c.cmd, got, rule, c.want)
		}
	}
	all := &PermissionRules{Allow: []string{"Bash"}}
	if got, _ := all.decide("bash", "a; b $(c)", "/proj"); got != ruleAllow {
		t.Error("Bash without a specifier covers every command")
	}
	deny := &PermissionRules{Deny: []string{"Bash(rm -rf *)"}}
	if got, _ := deny.decide("bash", "ls & rm -rf x", "/proj"); got != ruleDeny {
		t.Error("deny must see the command after &")
	}
}

// & starts another command, so what follows it counts too.
func TestBackgroundOperatorSeparatesCommands(t *testing.T) {
	for cmd, want := range map[string]bool{
		"ls & rm -rf x":           false,
		"ls & cat f":              true,
		`ls \>& rm -rf x`:         false,
		"grep x f 2>&1":           true,
		"ls &>/dev/null":          true,
		"ls &>/dev/null rm -rf x": false, // dash: ls &, then rm
		"ls >&out":                false,
		"ls >/dev/nullx":          false,
		"ls 2>/dev/null >&2":      true,
		"mkdir a & rm -rf x":      false,
		"cat f <&0":               true,
		"git status &\nrm -rf x&": false,
	} {
		if got := readOnlyCommand(cmd, "/proj"); got != want {
			t.Errorf("readOnlyCommand(%q) = %v, want %v", cmd, got, want)
		}
	}
	if changesOwnFiles(&Config{Workspace: t.TempDir()}, "mkdir a & make") {
		t.Error("accept edits would run make")
	}
}

// "Don't ask again for npm test" covers npm test, not what is chained to it.
func TestSessionGrantDoesNotCoverOtherCommands(t *testing.T) {
	m := NewModes()
	m.allow("s", "bash:npm test")
	for cmd, want := range map[string]bool{
		"npm test":                 true,
		"npm test -- -v":           true,
		`npm test -- -t "a; b"`:    true,
		"git status && npm test":   true,
		"npm test; rm -rf x":       false,
		"npm test & rm -rf x":      false,
		"npm test $(rm -rf x)":     false,
		"npm test && npm run x":    false,
		"npm test # '\nrm -rf x#'": false,
	} {
		if got := commandAllowedBySession(m, "s", cmd, "/proj"); got != want {
			t.Errorf("%q = %v, want %v", cmd, got, want)
		}
	}
}
