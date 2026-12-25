package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/memory"
)

func TestMemoryPanel(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "")

	opts := plainOpts()
	opts.Workspace = t.TempDir()
	if err := os.WriteFile(filepath.Join(opts.Workspace, "AGENTS.md"), []byte("project instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(opts)
	m.width, m.height = 100, 40
	m.execCommand("/memory")
	view := m.View()
	for _, want := range []string{"Auto-memory  on", "User · ONLYBASH.md", "Project · AGENTS.md", "Auto memory · MEMORY.md"} {
		if !strings.Contains(view, want) {
			t.Errorf("missing %q in %s", want, view)
		}
	}
	if m.memoryPanel.toggleFocused || m.memoryPanel.selected != 1 || !strings.Contains(view, "Open learned notes folder") {
		t.Fatal("expected initial file focus and folder action")
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyTab}, kSpace)
	if !strings.Contains(m.View(), "Auto-memory  off") || strings.Contains(m.View(), "Auto memory · MEMORY.md") {
		t.Fatalf("toggle failed: %s", m.View())
	}
	m = pressKeys(t, m, kDown, kEsc)
	if m.memoryPanel != nil {
		t.Fatal("Escape did not close the Memory panel")
	}

	opts.RemoteServer = true
	m = newModel(opts)
	m.execCommand("/memory")
	if m.memoryPanel != nil {
		t.Fatal("opened local memory panel with a remote server")
	}
}

// S067-13: indexed files are listed after the loaded ones and open in the
// editor; those the model does not see say so.
func TestMemoryPanelIndexed(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "")
	t.Setenv("VISUAL", os.Args[0]) // any program that exists; it is not started
	opts := plainOpts()
	opts.Workspace = t.TempDir()
	for i := range 200 {
		dir := filepath.Join(opts.Workspace, fmt.Sprintf("svc%03d", i))
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Service"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := newModel(opts)
	m.indexer = memory.NewIndexer()
	m.width, m.height = 100, 40
	m.execCommand("/memory")
	p := m.memoryPanel
	if len(p.indexed) != 200 || p.shown == 0 || p.shown >= 200 {
		t.Fatalf("indexed %d, shown %d", len(p.indexed), p.shown)
	}
	loaded := len(p.files) - 200
	p.selected = loaded + 1
	view := m.View()
	if !strings.Contains(view, "For some files (load when one is used)") || !strings.Contains(view, "svc000/AGENTS.md") || strings.Contains(view, "not listed in the prompt") {
		t.Fatalf("view: %s", view)
	}
	if cmd := m.handleMemoryKey(kEnter); cmd == nil || p.problem != "" {
		t.Fatalf("Enter did not open the file: %q", p.problem)
	}
	p.selected = loaded + 200
	if view = m.View(); !strings.Contains(view, "svc199/ · not listed in the prompt") {
		t.Fatalf("view: %s", view)
	}
	if p.rows() != len(p.files)+1 { // the folder action stays last
		t.Fatalf("rows %d", p.rows())
	}
}

// In a narrow window every path and reason is there to its end, and the
// selected file stays in sight.
func TestMemoryPanelNarrow(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 60, 24
	root := "/work/" + strings.Repeat("a-long-folder/", 5) + "proj"
	p := &memorySheet{about: map[int]string{}}
	for i := range 9 {
		p.files = append(p.files, memory.File{Scope: "Import", Root: root, Name: fmt.Sprintf("docs/file%d.md", i)})
		p.about[i] = "not loaded: outside this folder: you said no · from CLAUDE.md"
	}
	m.memoryPanel = p
	for p.selected = 1; p.selected <= 9; p.selected++ {
		text := stripANSI(m.renderMemorySheet(60))
		for _, l := range strings.Split(text, "\n") {
			if ansi.StringWidth(l) > 60 {
				t.Errorf("wider than the window: %q", l)
			}
		}
		whole := strings.Join(strings.Fields(text), "")
		f := p.files[p.selected-1]
		if strings.Contains(text, "…") || !strings.Contains(whole, "yousaidno·fromCLAUDE.md"+f.Path()) || !strings.Contains(whole, fmt.Sprintf("❯Import·file%d.md", p.selected-1)) {
			t.Fatalf("file %d:\n%s", p.selected, text)
		}
		if n := strings.Count(text, "\n"); n > 24 {
			t.Errorf("%d rows in a window of 24", n)
		}
	}
}
