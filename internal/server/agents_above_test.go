package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
)

// An agent file at the top of the repository counts in a folder below, with
// its hooks and its servers, and not in a repository that is the home folder
// (card #466).
func TestAgentsOfTheRepository(t *testing.T) {
	home := t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	write := func(name, text string) {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const agent = "---\nname: rev\ndescription: Use it when a change is to be read.\nmcpServers:\n  - db:\n      command: db-server\nhooks:\n  Stop:\n    - hooks:\n        - {type: command, command: \"echo hi\"}\n---\nx"
	write("shop/.git/HEAD", "ref: refs/heads/main\n")
	write("shop/.claude/agents/rev.md", agent)
	write("shop/apps/web/x", "")
	write("notes/.claude/agents/rev.md", agent)
	write("notes/today/x", "")
	x := newExtensions("t", true)
	check := func(dir string, want bool) {
		t.Helper()
		dir = filepath.Join(home, filepath.FromSlash(dir))
		found := x.agentDefs(dir, "", nil)
		if d, err := found.Find("rev"); err != nil || (d != nil) != want {
			t.Errorf("agents: %+v %v", d, err)
		}
		if d, _ := (x.agentDefs(dir, "user", nil)).Find("rev"); d != nil {
			t.Error("it counts with --setting-sources user")
		}
		var labels []string
		for _, s := range hooks.LoadAll(dir).Sources {
			labels = append(labels, s.Name+" "+string(s.Status))
		}
		if got := strings.Join(labels, " "); (got == "rev not_approved") != want {
			t.Errorf("hooks: %q", got)
		}
		servers, err := config.MCPList(dir)
		if err != nil || (len(servers) == 1 && servers[0].Agent == "rev" && servers[0].NeedsApproval) != want {
			t.Errorf("servers: %+v %v", servers, err)
		}
		_, folders := configFiles(dir)
		if slices.Contains(folders, filepath.Join(home, "shop", ".claude", "agents")) != want {
			t.Errorf("watched: %q", folders)
		}
	}
	check("shop/apps/web", true)
	check("shop", true)
	write(".git/HEAD", "ref: refs/heads/main\n") // the home folder kept in git
	check("notes/today", false)
	check("shop/apps/web", true)
}
