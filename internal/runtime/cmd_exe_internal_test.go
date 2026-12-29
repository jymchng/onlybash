package runtime

import "testing"

// Without Git for Windows commands run in cmd.exe, where a ' quotes nothing and
// ^ and \ mean something else: a rule for echo must not cover the del behind it.
func TestRulesInCmdExe(t *testing.T) {
	hidden := []string{`echo 'a & del b.txt'`, `echo \" & del b.txt & echo \"`, `echo "a\" & del b.txt`}
	allowed := `echo a & echo "b"`
	for _, c := range hidden[:1] {
		if !allowRuleCovers("echo *", c, "/w") {
			t.Errorf("in sh %s is one echo", c)
		}
	}
	t.Setenv("ONLYBASH_SHELL", "cmd.exe")
	for _, c := range hidden {
		if allowRuleCovers("echo *", c, "/w") {
			t.Errorf("a rule for echo covers %s", c)
		}
		if readOnlyCommand(c, "/w") {
			t.Errorf("read-only: %s", c)
		}
	}
	if !allowRuleCovers("echo *", allowed, "/w") || !allowRuleCovers("npm run *", "npm run build", "/w") {
		t.Error("a rule covers nothing any more")
	}
	if readOnlyCommand("sort a.txt /O b.txt", "/w") {
		t.Error("sort /O writes a file")
	}
}
