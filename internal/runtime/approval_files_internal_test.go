package runtime

import (
	"os"
	"path/filepath"
	"strings"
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
		{permExternal, `{"to":"~/.onlybash/web/x","to":"y"}`, true},
		{permExternal, `{"cwd":"~/.onlybash","to":"web/x"}`, true},
		{permExternal, `{"cwd":"~/.onlybash","to":"skills/web/x"}`, true}, // the folder with the files, for the tool to work in
		{permExternal, `~/.onlybash/web/x`, true},                         // not JSON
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
	if err := os.Symlink(filepath.Dir(home), filepath.Join(cfg.Workspace, "above")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		class  permClass
		detail string
	}{
		{permEdit, "link/x"}, {permExec, "cp x link/x"}, {permExternal, `{"path":"link/x"}`}, {permExternal, `{"path":"` + filepath.ToSlash(cfg.Workspace) + `/link/x"}`},
		{permExternal, `{"path":"above/own/web/x"}`}, {permExternal, `{"dir":"above","name":"own/web/x"}`}, {permExternal, `{"dir":"above/own","name":"web"}`},
		{permExternal, `{"path":"link"}`}, {permExternal, `{"path":"above/own"}`}, {permExternal, `{"link/x":"y"}`},
	} {
		if !cfg.changesApprovals(c.class, c.detail) {
			t.Errorf("through a link: %s", c.detail)
		}
	}
	if cfg.changesApprovals(permExternal, `{"dir":"above","name":"notes/x"}`) {
		t.Error("a folder beside it")
	}
}

// It is asked several times about each call, so a long text is no burden.
func BenchmarkNamesApprovals(b *testing.B) {
	text := strings.Repeat("cp ~/.onlybash x web ", 50000)
	for b.Loop() {
		namesApprovals(text)
	}
}

func BenchmarkArgumentsNameApprovals(b *testing.B) {
	args := `{"text":"` + strings.Repeat("the hooks of a mcp /usr/lib/x page ", 30000) + `"}`
	for b.Loop() {
		argumentsNameApprovals(args, "/w")
	}
}
