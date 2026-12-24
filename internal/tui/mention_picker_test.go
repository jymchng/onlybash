package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/mcp"
)

// TestMentionTargetsIncludeRepositoriesAndMCPServers: the @picker offers
// repositories and MCP servers alongside agents and workspace files, and a
// filter matches each by name.
func TestMentionTargetsIncludeRepositoriesAndMCPServers(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.knownAgents = []agentSummary{{ID: "agt_1", Name: "researcher", Model: "m", Mode: "autonomous"}}
	m.repos = []string{"/home/user/project", "/home/user/other"}
	m.mcpStatus = []mcp.Status{
		{Name: "github", State: mcp.StateConnected, Tools: []string{"create_issue", "list_prs"}},
		{Name: "postgres", State: mcp.StateFailed},
	}
	m.files = []string{"main.go", "README.md"}

	all := m.mentionTargets("@")
	kinds := map[string]int{}
	for _, mt := range all {
		kinds[mt.Kind]++
	}
	if kinds["agent"] != 1 || kinds["repository"] != 2 || kinds["mcp"] != 2 || kinds["file"] != 2 {
		t.Fatalf("kinds %v", kinds)
	}

	repos := m.mentionTargets("@proj")
	if len(repos) != 1 || repos[0].Kind != "repository" || repos[0].Token != "@project" {
		t.Fatalf("repo filter: %+v", repos)
	}
	if desc := repos[0].Description; !strings.Contains(desc, "repository") || !strings.Contains(desc, "/home/user/project") {
		t.Fatalf("repo description %q", desc)
	}

	servers := m.mentionTargets("@git")
	if len(servers) != 1 || servers[0].Kind != "mcp" || servers[0].Token != "@github" {
		t.Fatalf("mcp filter: %+v", servers)
	}
	if desc := servers[0].Description; !strings.Contains(desc, "MCP server") || !strings.Contains(desc, "connected") || !strings.Contains(desc, "2 tools") {
		t.Fatalf("mcp description %q", desc)
	}

	files := m.mentionTargets("@main")
	if len(files) != 1 || files[0].Kind != "file" || files[0].Token != "@main.go" {
		t.Fatalf("file filter: %+v", files)
	}
}

// TestCommandThenMentionOpensPicker: typing "@" after a slash command
// ("/goal @") opens the mention picker (not the command menu) and Enter or
// Tab completes the chosen token, keeping the command in front.
func TestCommandThenMentionOpensPicker(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.repos = []string{"/home/user/onlybash"}
	m.mcpStatus = []mcp.Status{{Name: "github", State: mcp.StateConnected}}
	m.files = []string{"main.go"}
	for _, ch := range "/goal @" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	if !m.mentionOpen || m.menuOpen {
		t.Fatalf("after /goal @: mentionOpen=%v menuOpen=%v", m.mentionOpen, m.menuOpen)
	}
	if got := m.mentionTargets(activeToken(m.input.Value())); len(got) == 0 {
		t.Fatal("picker has no targets")
	}
	// Type a filter that matches a repository.
	for _, ch := range "only" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	toks := m.mentionTargets(activeToken(m.input.Value()))
	if len(toks) != 1 || toks[0].Kind != "repository" || toks[0].Token != "@onlybash" {
		t.Fatalf("filtered targets %+v", toks)
	}
	if v := m.View(); !strings.Contains(v, "@onlybash") || !strings.Contains(v, "repository") {
		t.Fatalf("picker view missing repository row:\n%s", v)
	}
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if got := m.input.Value(); got != "/goal @onlybash " {
		t.Fatalf("accepted value %q", got)
	}
	if m.mentionOpen {
		t.Fatal("picker should close after accepting")
	}

	// Tab accepts a mention too, matching an MCP server.
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	m = mm.(model)
	m.input.SetValue("/compact @git")
	m.input.CursorEnd()
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = mm.(model)
	if !m.mentionOpen {
		t.Fatal("mention picker did not open for /compact @gitx")
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m = mm.(model)
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = mm.(model)
	if got := m.input.Value(); got != "/compact @github " {
		t.Fatalf("Tab accepted %q", got)
	}
	if m.mentionOpen {
		t.Fatal("picker should close after Tab")
	}
}

// TestWorkspaceRepos: the workspace's own repository (walking up from a
// subdirectory), repositories nested directly in the workspace, and each
// working directory's repository are found; duplicates drop; two repositories
// with the same name are told apart.
func TestWorkspaceRepos(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	mk := func(p string) string {
		dir := filepath.Join(base, p)
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	main := mk("main")
	sub := filepath.Join(main, "pkg", "inner")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	child := mk("main/child-repo")
	extra := mk("elsewhere/add")
	// A linked worktree has a .git file, not a directory.
	wt := filepath.Join(base, "elsewhere", "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(base, "main", ".git", "worktrees", "wt")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The workspace is a subdirectory of main; add-dirs are sorted.
	got := workspaceRepos(sub, []string{child, extra, wt}, 20)
	want := []string{main, extra, wt, child}
	if len(got) != len(want) {
		t.Fatalf("repos %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("repos[%d]=%q want %q (all %v)", i, got[i], want[i], got)
		}
	}

	// A directory that is not in a repository yields nothing.
	if got := workspaceRepos(t.TempDir(), nil, 20); len(got) != 0 {
		t.Fatalf("non-repo workspace yielded %v", got)
	}

	// Two repositories sharing a base name get distinct tokens.
	a := filepath.Join(base, "one", "same")
	b := filepath.Join(base, "two", "same")
	roots := []string{a, b}
	na, nb := repoMentionName(a, roots), repoMentionName(b, roots)
	if na == nb {
		t.Fatalf("duplicate repo tokens %q", na)
	}
	if na != "one/same" || nb != "two/same" {
		t.Fatalf("tokens %q, %q", na, nb)
	}
}

// Enter sends a prompt that ends in a mention the picker has nothing for, such
// as some lines of a file.
func TestEnterSendsMentionedLines(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.files = []string{"main.go"}
	for _, ch := range "why @main.go#10-20" {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if v := m.input.Value(); v != "" || !strings.Contains(strings.Join(m.history, ""), "why @main.go#10-20") {
		t.Errorf("still in the input: %q\n%q", v, m.history)
	}
}
