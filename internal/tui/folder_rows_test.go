package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/i18n"
)

// A folder longer than the window is on the Workspace tab whole, on lines that
// fit, in each language.
func TestLongFolderInPermissions(t *testing.T) {
	inGerman(t)
	dir := filepath.Join(t.TempDir(), strings.Repeat("a-long-name-", 8), "the-end")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	dir, err := os.Getwd() // as the page has it
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(plainOpts())
	m.opts.AddDirs = []string{dir}
	for _, lang := range []string{"en", "de"} {
		i18n.Use(lang)
		for _, width := range []int{60, 100} {
			m.width, m.height = width, 40
			m.openPermissions()
			m.permPanel.tab = permTabWorkspace
			_, page, _ := strings.Cut(stripANSI(m.renderPermissionsSheet(width)), i18n.Look(allPermTabs[permTabAuto])) // below the tabs
			for l := range strings.Lines(page) {
				if lipgloss.Width(strings.TrimRight(l, "\n ")) > width {
					t.Errorf("%s: wider than %d columns: %q", lang, width, l)
				}
			}
			if n := strings.Count(strings.Join(strings.Fields(page), ""), dir); n != 2 {
				t.Errorf("%s, %d columns: the folder is there whole %d times, want 2:\n%s", lang, width, n, page)
			}
			m.permPanel.confirm = &permConfirm{dir: dir}
			page = stripANSI(m.renderPermissionsSheet(width))
			if lipgloss.Width(page) > width || !strings.Contains(strings.Join(strings.Fields(page), ""), dir) {
				t.Errorf("%s, %d columns, to remove it:\n%s", lang, width, page)
			}
		}
	}
}
