package tui

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

var updateKeys = flag.Bool("update-keys", false, "rewrite testdata/keys.golden")

// playKeys sends a fixed random run of keys to a prompt and writes down what
// each one led to.
func playKeys(m model) string {
	rng := rand.New(rand.NewSource(213))
	named := []tea.KeyType{tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd, tea.KeyBackspace,
		tea.KeyDelete, tea.KeyEsc, tea.KeyCtrlJ, tea.KeyCtrlA, tea.KeyCtrlE, tea.KeyCtrlK, tea.KeyCtrlU, tea.KeyCtrlW,
		tea.KeyCtrlS, tea.KeyCtrlR, tea.KeyCtrlF, tea.KeyTab, tea.KeySpace, tea.KeyPgUp, tea.KeyPgDown}
	texts := []string{"h", "j", "k", "l", "w", "d", "x", "u", "i", "0", "$", ".", "v", "p", "/", "@", "!", "?", "(", "日", "é", "end", "up here", "dd"}
	var out strings.Builder
	for i := 0; i < 1000; i++ {
		if i%25 == 0 { // some keys mean something else on an empty prompt
			m.setComposed("")
			m.histSearch, m.find, m.stashedDraft = nil, nil, nil
			m.menuOpen, m.mentionOpen, m.histPos = false, false, -1
			m.leaveShellMode()
		}
		var k tea.KeyMsg
		switch n := rng.Intn(10); {
		case n < 5:
			k = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(texts[rng.Intn(len(texts))])}
		case n < 9:
			k = tea.KeyMsg{Type: named[rng.Intn(len(named))]}
			if k.Type == tea.KeySpace {
				k.Runes = []rune{' '}
			}
		default:
			k = tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune([]string{"one", "a\nb", "1\n2\n3\n4\n5"}[rng.Intn(3)])}
		}
		next, _ := m.Update(k)
		m = next.(model)
		if m.overlay != nil { // ← on an empty prompt opened the agent hub
			m.overlay = nil
		}
		fmt.Fprintf(&out, "%q %q %d", k.String(), strings.Join(m.inputLines(), "\n"), m.input.Position())
		for _, s := range []struct {
			on   bool
			name string
		}{{m.menuOpen, "menu"}, {m.mentionOpen, "mention"}, {m.shellMode, "shell"}, {m.showHelp, "help"}, {m.histSearch != nil, "history"}, {m.find != nil, "search"}, {m.stashedDraft != nil, "stash"}} {
			if s.on {
				out.WriteString(" " + s.name)
			}
		}
		out.WriteString("\n")
	}
	return out.String()
}

// keys.golden was written by the code as it was before vim mode: with the
// setting off every key does what it did.
func TestKeysWithEditorModeNormal(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	m := newModel(Options{Workspace: "/w"})
	m.width, m.height = 100, 30
	m.inputHistory = []string{"earlier", "two\nlines"}
	got := playKeys(m)
	path := filepath.Join(testDir, "testdata", "keys.golden")
	if *updateKeys {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a, b := strings.Split(got, "\n"), strings.Split(strings.ReplaceAll(string(want), "\r\n", "\n"), "\n")
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			t.Fatalf("key %d:\n got %s\nwant %s", i, a[i], b[i])
		}
	}
	if len(a) != len(b) {
		t.Fatalf("%d keys, want %d", len(a), len(b))
	}
}

var testDir, _ = os.Getwd()
