package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/lsp"
)

// A language server can run the project's code: it starts only in a
// repository that the person trusts, and reads only what the agent may.
func TestLanguageServerNeedsTrust(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, name := range []string{"a.x", "no.x", "b.y"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("F\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// It is no language server, but it leaves a mark when it is started.
	marker := filepath.Join(home, "started")
	started := func() bool { _, err := os.Stat(marker); return err == nil }
	cfg := &Config{
		Workspace: dir, Rules: &PermissionRules{Deny: []string{"Read(no.x)"}},
		Languages: &Languages{Manager: &lsp.Manager{}, Servers: []*lsp.Server{{Name: "x", Command: "git", Args: []string{"init", "-q", marker}, Languages: map[string]string{".x": "x"}}}},
	}
	tool := NewEngine(Options{}).lspTool(cfg, &Workspace{Workspace: dir})
	if !strings.HasSuffix(tool.schema.Description, ": .x") {
		t.Error(tool.schema.Description)
	}
	try := func(path, want string) {
		t.Helper()
		args, _ := json.Marshal(map[string]any{"operation": lsp.Hover, "path": path, "line": 1, "symbol": "F"})
		if got := fmt.Sprint(tool.exec(context.Background(), args).Data); !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %q", path, got, want)
		}
	}
	defer cfg.Languages.Manager.Close()
	try("a.x", "onlybash trust")
	if started() {
		t.Error("a server started in a repository that nobody trusts")
	}
	if cfg.watchFiles("touch a.x") != nil {
		t.Error("commands are watched in a repository that nobody trusts")
	}
	q, err := config.AskAboutFolder(dir)
	if err != nil || q == nil || q.Answer(true) != nil {
		t.Fatal(q, err)
	}
	try("no.x", "denied by the rule")
	if started() {
		t.Error("a server started for a file that the agent may not read")
	}
	try("a.x", "stopped")
	if !started() {
		t.Error("the server does not start in a trusted repository, so this test shows nothing")
	}
	cfg.Languages.root = "" // the next run
	if cfg.watchFiles("touch a.x") == nil || cfg.watchFiles("ls") != nil {
		t.Error("commands that change files are watched, others are not")
	}
	cfg.Workspace = t.TempDir() // as into a worktree
	if cfg.watchFiles("touch a.x") != nil {
		t.Error("the watch stays with the old folder")
	}
	cfg.Workspace = dir
	try("b.y", "no language server is installed")
}
