package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/tui"
)

// doctor, config check and the rules without effect know the agent files of
// the repository's top, and doctor says when their list is long (card #466).
func TestAgentFilesOfTheRepositoryAreChecked(t *testing.T) {
	home := t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "ONLYBASH_HOME": filepath.Join(home, ".onlybash"), "ONLYBASH_MANAGED_SETTINGS": filepath.Join(home, "none.json")} {
		t.Setenv(k, v)
	}
	sub := filepath.Join(home, "shop", "apps")
	write := func(name, text string) {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("shop/.git/HEAD", "ref: refs/heads/main\n")
	write("shop/apps/x", "")
	write("shop/.claude/agents/bad.md", "nothing")
	write("shop/.claude/agents/dead.md", "---\nname: dead\ndescription: d\ndisallowedTools: Bahs\n---\nx")
	t.Chdir(sub)
	if dead := tui.DeadRules(tui.RuleSources{Dir: sub}); len(dead) != 1 || !strings.Contains(dead[0].Text, "Bahs matches no tool") {
		t.Errorf("%+v", dead)
	}
	_, out, _ := run("config", "check")
	if !strings.Contains(out, "bad.md") {
		t.Errorf("config check:\n%s", out)
	}
	const long = "take about "
	_, out, _ = run("doctor")
	if !strings.Contains(out, "1 usable, 1 not") || strings.Contains(out, long) {
		t.Errorf("doctor:\n%s", out)
	}
	for i := range 45 {
		write(fmt.Sprintf("shop/.claude/agents/a%d.md", i), fmt.Sprintf("---\nname: a%d\ndescription: %s\n---\nx", i, strings.Repeat("d", 1500)))
	}
	if _, out, _ = run("doctor"); !strings.Contains(out, "46 usable, 1 not") || !strings.Contains(out, long) {
		t.Errorf("doctor with a long list:\n%s", out)
	}
}
