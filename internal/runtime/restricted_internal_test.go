package runtime

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

func TestRestrictedFiles(t *testing.T) {
	base := t.TempDir()
	project, added, outside := filepath.Join(base, "project"), filepath.Join(base, "added"), filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(project, ".git", "hooks"), added, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(project, "a.txt"), filepath.Join(added, "b.txt"), filepath.Join(outside, "secret")} {
		if err := os.WriteFile(f, []byte("text"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &Config{Workspace: project, ExtraDirs: []string{added}, Restricted: true}
	refused := map[string]bool{filepath.Join(outside, "secret"): true, filepath.Join(project, "..", "outside", "secret"): true}
	links := os.Symlink(outside, filepath.Join(project, "away")) == nil && os.Symlink(filepath.Join(project, ".git"), filepath.Join(project, "history")) == nil
	if links {
		refused[filepath.Join(project, "away", "secret")] = true
	}
	for path, no := range map[string]bool{filepath.Join(project, "a.txt"): false, filepath.Join(added, "b.txt"): false} {
		refused[path] = no
	}
	for path, no := range refused {
		data, err := readHostFile(cfg, path)
		if (err != nil) != no || !no && string(data) != "text" || (checkHostFile(cfg, path, false) != nil) != no {
			t.Errorf("read %s: %q %v", path, data, err)
		}
	}
	written := map[string]bool{"new/deep/file.txt": true, "a.txt": true, ".gitignore": true,
		".git/hooks/pre-commit": false, ".git/config": false, ".GIT/config": false, "sub/.git/config": false, ".claude/settings.json": false,
		".onlybash/settings.json": false, ".mcp.json": false, "../outside/new": false}
	if links {
		written["away/new"], written["history/config"] = false, false
	}
	for path, yes := range written {
		full := filepath.Join(project, filepath.FromSlash(path))
		if err := writeHostFile(cfg, full, []byte("new")); (err == nil) != yes || (checkHostFile(cfg, full, true) == nil) != yes {
			t.Errorf("write %s: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); err == nil {
		t.Error("written outside")
	}
	cfg.Rules = &PermissionRules{Deny: []string{"Read(b.txt)"}}
	names, err := cfg.listRestricted(project)
	if err != nil || !strings.Contains(string(names), "a.txt\n") || !strings.Contains(string(names), "new/\n") {
		t.Errorf("%s %v", names, err)
	}
	if _, err := cfg.listRestricted(outside); err == nil {
		t.Error("a folder outside is listed")
	}
}

func TestRestrictedTools(t *testing.T) {
	for spec, want := range map[string][]string{
		"":                  {"read", "write", "task", "mcp__x__y"},
		"Bash,Read":         {"bash", "read", "write", "task", "shell_output", "mcp__x__y"},
		"default":           {"read", "write", "task", "mcp__x__y"},
		"web_fetch":         {"read", "write", "web_fetch", "task", "mcp__x__y"},
		"WebFetch Workflow": {"read", "write", "web_fetch", "task", "mcp__x__y"},
	} {
		r := newToolRegistry()
		for _, n := range []string{"bash", "read", "write", "web_fetch", "task", "skill", "send_message", "spawn_session", "reminder", "enter_worktree", "lsp", "workflow", "shell_output", "a_later_tool", "mcp__x__y"} {
			r.register(tool{schema: model.ToolSchema{Name: n}})
		}
		restrictTools(r, spec)
		if !slices.Equal(r.order, want) {
			t.Errorf("%q: %v, want %v", spec, r.order, want)
		}
	}
}
