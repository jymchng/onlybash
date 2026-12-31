package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

func diffRepo(t *testing.T, dir string) func(args ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	return git
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func diffKeys(t *testing.T, m model, keys ...string) model {
	t.Helper()
	types := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "down": tea.KeyDown, "up": tea.KeyUp, "tab": tea.KeyTab, "right": tea.KeyRight, "end": tea.KeyEnd, "ctrl+x": tea.KeyCtrlX}
	if m.diff != nil { // m itself stays as it is
		d := *m.diff
		m.diff = &d
	}
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if typ, ok := types[k]; ok {
			msg = tea.KeyMsg{Type: typ}
		}
		next, cmd := m.Update(msg)
		m = next.(model)
		if cmd == nil {
			continue
		}
		if read, ok := cmd().(diffReadMsg); ok {
			next, _ = m.Update(read)
			m = next.(model)
		}
	}
	return m
}

func TestDiffCommand(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m = do(t, m, m.diffCommand())
	if m.diff != nil || !strings.Contains(screen(m), "Not a git repository") {
		t.Fatal("outside git")
	}
	git := diffRepo(t, dir)
	put(t, "a.txt", "one\n")
	git("add", "a.txt")
	git("commit", "-qm", "init")
	git("checkout", "-qb", "topic")
	put(t, "b.txt", "committed\n")
	git("add", "b.txt")
	git("commit", "-qm", "b")
	put(t, "a.txt", "two\n")
	put(t, "new.txt", "x\n\x1b[31my\n")
	put(t, "a_test.go", "package a\n")

	view := func(m model) string { return stripANSI(m.renderDiffPanel(m.width)) }
	has := func(m model, what string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(view(m), w) {
				t.Fatalf("%s: missing %q:\n%s", what, w, view(m))
			}
		}
	}
	m = do(t, m, m.diffCommand())
	has(m, "list", "Uncommitted changes", "3 files changed  +4 -1", "+1 -1    a.txt", "new.txt · new", "1 file of tests or generated")
	if strings.Contains(view(m), "b.txt") || strings.Contains(view(m), "a_test.go") {
		t.Fatalf("too much:\n%s", view(m))
	}
	if narrow := stripANSI(m.renderDiffPanel(40)); !strings.Contains(narrow, "esc to close") {
		t.Errorf("the keys are cut off:\n%s", narrow)
	}
	folded := diffKeys(t, m, "end", "enter")
	has(folded, "unfolded", "a_test.go")
	open := diffKeys(t, m, "enter")
	has(open, "file", "@@ -1 +1 @@", "-one", "+two", "[ask]")
	// What a file holds cannot drive the terminal.
	if other := diffKeys(t, m, "down", "enter"); strings.Contains(other.renderDiffPanel(100), "\x1b[31my") {
		t.Error("an escape of the file reached the screen")
	}

	open = diffKeys(t, open, "tab", "enter")
	has(open, "asked", "asked ✓")
	closed := diffKeys(t, open, "esc", "esc")
	if closed.diff != nil || !strings.Contains(closed.input.Value(), "[Pasted text #1") || !strings.Contains(closed.pastes[1], "Changes of a.txt") || !strings.Contains(closed.pastes[1], "\n+two\n") {
		t.Errorf("prompt %q, %v", closed.input.Value(), closed.pastes)
	}

	branch := diffKeys(t, m, "ctrl+x", "b")
	has(branch, "branch", "Changes of this branch", "since it left main", "b.txt", "4 files changed")
	// Kept for the repository.
	again := newModel(plainOpts())
	again.width, again.height = 100, 40
	again = do(t, again, again.diffCommand())
	has(again, "kept", "Changes of this branch")
	has(diffKeys(t, again, "ctrl+x", "b"), "session", "This conversation has changed nothing yet.")
}

func TestDiffOfTurnsAndRepositories(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	root, asked := t.TempDir(), ""
	for _, name := range []string{"api", "shop"} {
		git := diffRepo(t, filepath.Join(root, name))
		git("commit", "-q", "--allow-empty", "-m", "init")
		put(t, filepath.Join(root, name, name+".txt"), "x\n")
	}
	t.Chdir(root) // in no repository itself
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/diff") {
			asked = r.URL.Query().Get("task_id")
			_ = json.NewEncoder(w).Encode(map[string]any{"patch": "diff --git a/old name.go b/new name.go\nsimilarity index 90%\nrename from old name.go\nrename to new name.go\n--- a/old name.go\t\n+++ b/new name.go\t\n@@ -1,2 +1,2 @@\n same\n--- was\n+++ now\ndiff --git \"a/caf\\303\\251\" \"b/caf\\303\\251\"\nnew file mode 100644\nBinary files /dev/null and \"b/caf\\303\\251\" differ\n"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"prompts": []map[string]any{
			{"n": 1, "task_id": "tsk_1", "text": "just talk"}, {"n": 2, "task_id": "tsk_2", "text": "rename it", "files": 2}}})
	}))
	defer ts.Close()
	o := plainOpts()
	o.Client = client.New(ts.URL)
	m := newModel(o)
	m.width, m.height, m.sessionID = 100, 40, "ses_a"
	m = do(t, m, m.diffCommand())
	view := func(m model) string { return stripANSI(m.renderDiffPanel(m.width)) }
	if v := view(m); !strings.Contains(v, "[api]  shop") || !strings.Contains(v, "api.txt") || !strings.Contains(v, "source Current") {
		t.Fatalf("first repository:\n%s", v)
	}
	if v := view(diffKeys(t, m, "right")); !strings.Contains(v, "[shop]") || !strings.Contains(v, "shop.txt") {
		t.Fatalf("second repository:\n%s", v)
	}
	m = diffKeys(t, m, "tab", "down", "enter")
	v := view(m)
	for _, want := range []string{"Changes of one turn", "source T1 rename it", "+1 -1    new name.go · was old name.go", "café · new, binary"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	if asked != "tsk_2" {
		t.Errorf("asked for %q", asked)
	}
	if v := view(diffKeys(t, m, "enter")); strings.Contains(v, "[ask]") {
		t.Errorf("a turn's file has an ask button:\n%s", v)
	}
}

// The daemon could not look at the files of the turn that runs in time.
func TestDiffWithoutTheTurnThatRuns(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"patch": "", "behind": true})
	}))
	defer ts.Close()
	var got diffReadMsg
	got.fromSession(t.Context(), client.New(ts.URL), "ses_a", "")
	if got.err != nil || !strings.HasPrefix(got.note, "Without the turn that runs") {
		t.Errorf("%q, %v", got.note, got.err)
	}
}
