package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	onlybash "github.com/jymchng/onlybash"
	"github.com/jymchng/onlybash/internal/changelog"
)

func TestChangelogPanel(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 50, 30
	m.opts.UpdatedFrom = "0.8.2"
	m.execCommand("/release-notes")
	m.info.log.all = changelog.Parse("## [0.8.3] - 2026-01-03\n### Fixed\n- **Three.** " + strings.Repeat("long words ", 60) + "THE END\n## [0.8.2] - 2026-01-02\n### Added\n- **Two.** About zebras.\n## [0.8.1] - 2026-01-01\n### Added\n- **One.** More.\n")
	view := func(want string, not ...string) {
		t.Helper()
		raw := stripANSI(m.renderInfoSheet(m.width))
		v := strings.Join(strings.Fields(raw), " ")
		if !strings.Contains(v, want) {
			t.Fatalf("no %q in\n%s", want, raw)
		}
		for _, n := range not {
			if strings.Contains(v, n) {
				t.Fatalf("%q in\n%s", n, raw)
			}
		}
		for _, l := range strings.Split(raw, "\n") {
			if lipgloss.Width(l) > m.width {
				t.Errorf("too wide: %q", l)
			}
		}
	}
	view("⌕ type to search ❯ 0.8.3 1 fix ── You updated from 0.8.2 ── 0.8.2 1 feature 0.8.1 1 feature")
	m = pressKeys(t, m, kEnter)
	view("0.8.3 · 2026-01-03 Fixed - Three. long words", "0.8.2")
	m.height = 15
	for range 10 {
		m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	}
	view("THE END")
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyUp})
	view("↓ 1 more", "THE END")
	m.height = 30
	m = pressKeys(t, m, kEsc)
	m = typeText(t, m, "Zebra")
	view("⌕ Zebra ❯ 0.8.2 1 feature", "0.8.3", "You updated")
	m = typeText(t, m, "x")
	view(`No release mentions "Zebrax". ↑/↓`)
	m = pressKeys(t, m, kEnter, kEsc)
	view("❯ 0.8.3")
	m = pressKeys(t, m, kEsc)
	if m.info != nil {
		t.Fatal("esc does not close")
	}
	m.execCommand("/changelog")
	if len(m.info.log.all) < 100 {
		t.Fatal("not this build's changelog")
	}
	n := len(m.info.log.all)
	m.opts.UpdatedFrom = m.info.log.all[2].Version
	for _, h := range []int{12, 15, 30} {
		// Long rows wrap at the narrow width: every release is shown or
		// counted, and the cursor stays in view.
		m.width, m.height = 50, h
		for sel := range 25 {
			m.info.log.sel = sel
			view("❯ " + m.info.log.all[sel].Version)
			raw, shown := stripANSI(m.renderInfoSheet(m.width)), 0
			rows := regexp.MustCompile(`(?m)^ +(?:❯ )?(Unreleased|\d+\.\d+\.\d+) `).FindAllStringSubmatch(raw, -1)
			last := rows[len(rows)-1][1]
			for shown < n && (shown == 0 || m.info.log.all[shown-1].Version != last) {
				shown++
			}
			view(fmt.Sprintf("↓ %d more ↑/↓ to select", n-shown))
		}
		m.width, m.info.log.sel = 100, 0
		view(fmt.Sprintf("↓ %d more ↑/↓ to select", n-max(1, h-14)))
		m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyDown})
		view("❯ " + m.opts.UpdatedFrom)
	}
	m.info.log.all = nil
	view("This build has no release notes.")
}

func TestUpdateNotice(t *testing.T) {
	rels := changelog.Parse(onlybash.Changelog)
	if rels[0].Version == "Unreleased" { // left out while it is empty
		rels = rels[1:]
	}
	o := plainOpts()
	o.Version, o.UpdatedFrom, o.JustUpdated = "v"+rels[0].Version, rels[3].Version, true
	want := "Updated from " + rels[3].Version + ": " + changelog.Summary(rels[:3]...)
	if body := strings.Join(newModel(o).history, ""); !strings.Contains(body, want) || !strings.Contains(body, "/changelog for details") {
		t.Errorf("no %q in %q", want, body)
	}
	o.JustUpdated = false
	if body := strings.Join(newModel(o).history, ""); strings.Contains(body, "Updated from") {
		t.Error("said again")
	}
}
