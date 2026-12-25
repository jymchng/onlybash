package server

import (
	"context"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@example.test"}, {"config", "user.name", "t"},
		{"config", "commit.gpgsign", "false"},
	} {
		if _, err := git(context.Background(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-q", "-m", "init"}} {
		if _, err := git(context.Background(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestWorktreeRemovedWhenUnchanged(t *testing.T) {
	ctx := context.Background()
	repo := gitRepo(t)
	wt, err := addWorktree(ctx, filepath.Join(repo, "sub"), "agent-one", ownBranch("agent-one"))
	if err != nil {
		t.Fatal(err)
	}
	if wt.Dir != filepath.Join(wt.Path, "sub") || wt.Branch != "onlybash/agent-one" {
		t.Fatalf("worktree: %+v", wt)
	}
	if _, err := os.Stat(filepath.Join(wt.Dir, "a.txt")); err != nil {
		t.Fatalf("checkout missing: %v", err)
	}
	// The main checkout stays clean: the worktrees folder ignores itself.
	if st, _ := git(ctx, repo, "status", "--porcelain"); st != "" {
		t.Fatalf("main repo dirty: %q", st)
	}
	if note := wt.finish(ctx); note != "" {
		t.Fatalf("unchanged worktree kept: %s", note)
	}
	if _, err := os.Stat(wt.Path); !os.IsNotExist(err) {
		t.Fatalf("worktree not removed: %v", err)
	}
	if out, _ := git(ctx, repo, "branch", "--list", wt.Branch); out != "" {
		t.Fatalf("branch not deleted: %q", out)
	}
}

func TestWorktreeKeptWithChanges(t *testing.T) {
	ctx := context.Background()
	repo := gitRepo(t)
	wt, err := addWorktree(ctx, repo, "agent-two", ownBranch("agent-two"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	note := wt.finish(ctx)
	if !strings.Contains(note, wt.Path) || !strings.Contains(note, "onlybash/agent-two") || !strings.Contains(note, "1 changed file(s)") {
		t.Fatalf("note: %q", note)
	}
	if _, err := os.Stat(filepath.Join(wt.Path, "new.txt")); err != nil {
		t.Fatalf("changes lost: %v", err)
	}
}

func TestWorktreeNeedsGitRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := addWorktree(context.Background(), t.TempDir(), "agent-x", ownBranch("agent-x")); err == nil {
		t.Fatal("worktree outside a repository")
	}
}

func TestWorktreesAddedTogether(t *testing.T) {
	repo := gitRepo(t)
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func(i int) {
			_, err := addWorktree(context.Background(), repo, "agent-par"+string(rune('a'+i)), ownBranch("agent-par"+string(rune('a'+i))))
			errs <- err
		}(i)
	}
	for i := 0; i < 4; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorktreeFailureLeavesNoBranch(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("folder permissions do not stop root, or anyone on Windows")
	}
	ctx := context.Background()
	repo := gitRepo(t)
	root := filepath.Join(repo, filepath.FromSlash(worktreeDir))
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o555); err != nil { // the worktree folder cannot be made
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	_, err := addWorktree(ctx, repo, "agent-blocked", ownBranch("agent-blocked"))
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "already exists") {
		t.Fatalf("the real error is hidden: %v", err)
	}
	if out, _ := git(ctx, repo, "branch", "--list", "onlybash/agent-blocked"); out != "" {
		t.Fatalf("failed add left branch %q", out)
	}
}

func TestTaskPermissionRulesMergeMetadata(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	task := &core.Task{Metadata: map[string]string{"allowed_tools": "Bash(git *)\nEdit", "disallowed_tools": "WebSearch"}}
	r := rulesOf(t, task)
	if r == nil || strings.Join(r.Allow, "|") != "Bash(git *)|Edit" || strings.Join(r.Deny, "|") != "WebSearch" {
		t.Fatalf("rules %+v", r)
	}
	if got := rulesOf(t, &core.Task{}); got != nil && (len(got.Allow)+len(got.Deny)) > 0 {
		t.Fatalf("no metadata, rules %+v", got)
	}
}

func TestRunEntriesMCPConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"proj":{"command":"p"},"dup":{"command":"old"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	extra := `{"dup":{"command":"new"},"mine":{"command":"m"}}`
	names := func(es []mcp.Entry) string {
		var out []string
		for _, e := range es {
			out = append(out, e.Name+":"+string(e.Scope)+":"+e.Config.Command)
		}
		return strings.Join(out, ",")
	}
	got := names(runEntries(dir, map[string]string{"mcp_config": extra}))
	if !strings.Contains(got, "dup:dynamic:new") || !strings.Contains(got, "mine:dynamic:m") || strings.Contains(got, "old") {
		t.Fatalf("merged: %s", got)
	}
	if got := names(runEntries(dir, map[string]string{"mcp_config": extra, "strict_mcp_config": "true"})); got != "dup:dynamic:new,mine:dynamic:m" {
		t.Fatalf("strict: %s", got)
	}
}

func TestBareIgnoresSettingsRules(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"deny":["Bash"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := rulesOf(t, &core.Task{}); r == nil || strings.Join(r.Deny, "|") != "Bash" {
		t.Fatalf("settings rules not read: %+v", r)
	}
	r := rulesOf(t, &core.Task{Metadata: map[string]string{"bare": "true", "disallowed_tools": "Write"}})
	if r == nil || strings.Join(r.Deny, "|") != "Write" {
		t.Fatalf("bare rules %+v", r)
	}
	if !namesWebTool("Read,WebFetch") || namesWebTool("Bash Read") {
		t.Fatal("namesWebTool")
	}
}
