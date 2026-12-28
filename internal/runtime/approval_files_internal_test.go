package runtime

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func TestChangesApprovals(t *testing.T) {
	home := filepath.Join(t.TempDir(), "own")
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, config.WebFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{Workspace: t.TempDir()}
	for _, c := range []struct {
		class  permClass
		detail string
		want   bool
	}{
		{permEdit, filepath.Join(home, config.WebFolder, "x"), true},
		{permEdit, "web/devices.json", false},
		{permEdit, ".onlybash/skills/web/SKILL.md", false},
		{permExec, "cp x '" + home + "/web/x'", true},
		{permExec, "cp -r x/. '" + home + "'", true},
		{permExec, "ls '" + home + "/web'", false},
		{permExec, "cp x '" + home + "/skills/web/y'", false},
		{permExternal, `{"to":["~/.onlybash/web/x"]}`, true},
		{permExternal, `{"command":"rm ~/.onlybash/mcp-approvals.json"}`, true},
		{permExternal, `{"to":"web/x","title":"the web"}`, false},
		{permWeb, "https://a.example/hook-approvals.json", false},
	} {
		if got := cfg.changesApprovals(c.class, c.detail); got != c.want {
			t.Errorf("%d %s: %v", c.class, c.detail, got)
		}
	}
	if err := os.Symlink(filepath.Join(home, config.WebFolder), filepath.Join(cfg.Workspace, "link")); err != nil {
		t.Skip(err)
	}
	for class, detail := range map[permClass]string{permEdit: "link/x", permExec: "cp x link/x"} {
		if !cfg.changesApprovals(class, detail) {
			t.Errorf("through a link: %s", detail)
		}
	}
}
