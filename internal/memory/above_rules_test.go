package memory

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Card #483: rules with paths of the folders above a project, with the files
// that they are for.
func TestAboveRules(t *testing.T) {
	home := homeDir(t)
	put(t, home, map[string]string{
		".claude/rules/own.md":           "---\npaths: \"*.go\"\n---\nthe person's",
		".onlybash/rules/all.md":         "---\npaths: \"*.go\"\n---\nhome",
		"work/.claude/rules/go.md":       "---\npaths: \"repo/**/*.go\"\n---\ngo",
		"work/.claude/rules/always.md":   "always",
		"work/.claude/rules/ts.md":       "---\npaths: \"*.ts\"\n---\nts",
		"work/repo/.git/HEAD":            "ref: refs/heads/main",
		"work/repo/.claude/rules/its.md": "---\npaths: \"*.go\"\n---\nits",
		"work/repo/a.go":                 "",
	})
	repo := filepath.Join(home, "work", "repo")
	index := indexOf(t, repo)
	index.Above = AboveRules(t.Context(), Above(repo))
	var got []string
	var files []File
	for _, s := range index.For(t.Context(), filepath.Join(repo, "a.go"), "") {
		rel, _ := filepath.Rel(home, s.File.Path())
		got = append(got, filepath.ToSlash(rel))
		files = append(files, s.File)
	}
	if want := []string{".onlybash/rules/all.md", "work/.claude/rules/go.md", ".claude/rules/own.md", "work/repo/.claude/rules/its.md"}; !slices.Equal(got, want) {
		t.Errorf("%v\nwant %v", got, want)
	}
	for why, im := range map[string]Imports{ImportOutside: {Dir: repo}, ImportDeclined: {Dir: repo, Declined: true}, "": {Dir: repo, Outside: true}} {
		var texts []string
		for _, l := range Load(t.Context(), files, im) {
			if l.Why != "" && l.Why != why || l.Why == "" == (l.File.Above && why != "") {
				t.Errorf("%q: %s: %q", why, l.File.Name, l.Why)
			}
			if l.Text != "" {
				texts = append(texts, strings.TrimSpace(l.Text))
			}
		}
		if want := map[bool]string{true: "home go the person's its", false: "the person's its"}[why == ""]; strings.Join(texts, " ") != want {
			t.Errorf("%q: %q", why, texts)
		}
	}
	if text := index.Prompt(MaxIndexBytes, repo); strings.Contains(text, "rules/ts.md") {
		t.Errorf("the prompt names them: %s", text)
	}
}

// Outside the home folder, a place where others may write is not read.
func TestAboveRulesOfOthers(t *testing.T) {
	homeDir(t)
	root := realDir(t)
	put(t, root, map[string]string{"team/.claude/rules/r.md": "---\npaths: \"*\"\n---\nr", "team/x/CLAUDE.md": "x"})
	count := func(want int) {
		t.Helper()
		if runtime.GOOS == "windows" {
			want = 0
		}
		if got := AboveRules(t.Context(), []string{filepath.Join(root, "team")}); len(got) != want {
			t.Errorf("%d rules, want %d", len(got), want)
		}
	}
	for _, step := range []struct {
		name string
		mode os.FileMode
		want int
	}{{"team", 0o755, 1}, {"team/.claude/rules", 0o777, 0}, {"team/.claude/rules", 0o755, 1}, {"team", 0o777, 0}} {
		if err := os.Chmod(filepath.Join(root, "team/.claude/rules"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(root, "team/.claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(root, step.name), step.mode); err != nil {
			t.Fatal(err)
		}
		count(step.want)
	}
}
