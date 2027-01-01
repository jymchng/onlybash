package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/filelist"
)

func writeTree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// PRD-050 S50-1/S50-2: in a git work tree, ignored files are left out and
// deep files and their folders are listed.
func TestWorkspaceFilesGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Skip(string(out))
	}
	writeTree(t, dir, ".gitignore", "internal/tui/app.go", "node_modules/x/index.js", "build/out.bin", "cmd/main.go")
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("node_modules/\nbuild/\n"), 0o644)
	got := strings.Join(filelist.Mentionable(dir, 1000, false), ",")
	for _, want := range []string{"internal/tui/app.go", "internal/tui/", "internal/", "cmd/main.go"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "node_modules") || strings.Contains(got, "build/") {
		t.Fatalf("ignored paths listed: %s", got)
	}
}

// S50-3: outside git the walk honours .gitignore, including "!" and "**".
func TestWorkspaceFilesWalkIgnores(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "a/keep.go", "a/drop.tmp", "a/keep.tmp", "logs/x/y.txt", "deep/x/gen/z.go", "deep/x/real.go")
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.tmp\n!keep.tmp\nlogs/\ndeep/**/gen/\n"), 0o644)
	got := strings.Join(filelist.Walk(t.Context(), dir, 100, 0), ",")
	if !strings.Contains(got, "a/keep.go") || !strings.Contains(got, "a/keep.tmp") || !strings.Contains(got, "deep/x/real.go") {
		t.Fatalf("kept files missing: %s", got)
	}
	for _, bad := range []string{"drop.tmp", "logs/", "gen/z.go"} {
		if strings.Contains(got, bad) {
			t.Fatalf("%s listed: %s", bad, got)
		}
	}
}

// S50-4: fuzzy ranking puts the base-name match first.
func TestFuzzyMentionRanking(t *testing.T) {
	m := newModel(plainOpts())
	m.files = []string{"docs/api.md", "internal/api/app_test.go", "internal/tui/app.go", "internal/tui/approvals.go", "cmd/onlybash/app_runner.go"}
	got := m.mentionTargets("@app.go")
	if len(got) == 0 || got[0].Token != "@internal/tui/app.go" {
		t.Fatalf("ranking: %+v", got)
	}
	if got := m.mentionTargets("@itui/app"); len(got) == 0 || got[0].Token != "@internal/tui/app.go" {
		t.Fatalf("path query: %+v", got)
	}
	if got := m.mentionTargets("@zzz"); len(got) != 0 {
		t.Fatalf("non-match: %+v", got)
	}
}

// S50-5: a big index stays fast to filter.
func BenchmarkMentionTargets50k(b *testing.B) {
	m := newModel(plainOpts())
	for i := 0; i < 50_000; i++ {
		m.files = append(m.files, fmt.Sprintf("pkg%03d/sub%02d/file_%05d.go", i%500, i%37, i))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.mentionTargets("@file_4999")
	}
}
