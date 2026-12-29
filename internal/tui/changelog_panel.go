package tui

// /changelog, also /release-notes, after Claude Code 2.1.355: a list of the
// releases with what each brings, a line where the last update started, and
// a page for each. Typing searches. The first start after an update says it
// in two lines under the header.

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/changelog"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
	updater "github.com/jymchng/onlybash/internal/update"
)

type changelogView struct {
	all   []changelog.Release
	query string
	sel   int
	page  *changelog.Release
}

func (m *model) openChangelog() {
	m.info = &infoSheet{tabs: []string{i18n.Mark("Changelog")}, log: &changelogView{all: changelog.Releases()}}
	m.menuOpen, m.mentionOpen = false, false
}

// shown is the releases that mention the query.
func (v *changelogView) shown() []changelog.Release {
	q := strings.ToLower(strings.TrimSpace(v.query))
	if q == "" {
		return v.all
	}
	var out []changelog.Release
	for _, r := range v.all {
		if strings.HasPrefix(r.Version, q) || slices.ContainsFunc(r.Sections, func(s changelog.Section) bool {
			return slices.ContainsFunc(s.Items, func(it string) bool { return strings.Contains(strings.ToLower(it), q) })
		}) {
			out = append(out, r)
		}
	}
	return out
}

func (m *model) handleChangelogKey(msg tea.KeyMsg) {
	s, v := m.info, m.info.log
	page := max(5, m.height-10)
	if v.page != nil {
		switch msg.String() {
		case "esc", "left", "enter":
			v.page, s.scroll = nil, 0
		case "ctrl+c":
			m.info = nil
		case "up":
			s.scroll = max(0, s.scroll-1)
		case "down":
			s.scroll++ // the sheet stops at the end
		case "pgup":
			s.scroll = max(0, s.scroll-page)
		case "pgdown", " ":
			s.scroll += page
		case "home":
			s.scroll = 0
		}
		return
	}
	rows := v.shown()
	last := max(0, len(rows)-1)
	switch msg.String() {
	case "ctrl+c":
		m.info = nil
	case "esc":
		if v.query == "" {
			m.info = nil
		}
		v.query, v.sel = "", 0
	case "up":
		v.sel = max(0, v.sel-1)
	case "down":
		v.sel = min(last, v.sel+1)
	case "pgup":
		v.sel = max(0, v.sel-page)
	case "pgdown":
		v.sel = min(last, v.sel+page)
	case "enter", "right":
		if v.sel < len(rows) {
			v.page, s.scroll = &rows[v.sel], 0
		}
	case "backspace":
		if r := []rune(v.query); len(r) > 0 {
			v.query, v.sel = string(r[:len(r)-1]), 0
		}
	default:
		if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
			text := string(msg.Runes)
			if text == "" {
				text = " "
			}
			v.query, v.sel = v.query+stripANSI(text), 0
		}
	}
}

// changelogTab is the open page, or the list with the cursor kept in view.
func (m *model) changelogTab(width int) []string {
	v, st := m.info.log, m.styles
	if v.page != nil {
		title := v.page.Version
		if v.page.Date != "" {
			title += st.dim.Render(" · " + v.page.Date)
		}
		out := []string{st.bold.Render(title)}
		for _, l := range changelog.Lines(*v.page, width-4, false) {
			if !strings.HasPrefix(l, " ") {
				l = st.bold.Render(l)
			}
			out = append(out, l)
		}
		return out
	}
	search := v.query
	if search == "" {
		search = st.dim.Render(i18n.T("type to search"))
	}
	out := []string{"⌕ " + search, ""}
	rows := v.shown()
	switch {
	case len(v.all) == 0:
		return []string{st.dim.Render(i18n.F("This build has no release notes. See %s", "github.com/"+updater.Repo+"/releases"))}
	case len(rows) == 0:
		return append(out, st.dim.Render(i18n.F("No release mentions %q.", v.query)))
	}
	// The sheet shows max(5, height-10) lines: search, blank, "updated from"
	// and "more" are four of them. A long row takes several.
	room := max(1, m.height-14)
	line := func(i int) string {
		l := fmt.Sprintf("%-9s", rows[i].Version)
		if i == v.sel {
			l = st.accent.Render("❯ " + l)
		} else {
			l = "  " + l
		}
		l = st.hit(hitEnter, i, i == v.sel) + l + " " + st.dim.Render(releaseSummary(rows[i]))
		if room == 1 {
			l = clipMark + l // no place for a second line
		}
		return l
	}
	height := func(i int) int { return 1 + rowsOf(line(i), max(10, width-4)) }
	// The cursor's row is the last one of a list that is scrolled down.
	sel := max(0, min(v.sel, len(rows)-1))
	first, end, used := 0, 0, 0
	for ; end < len(rows) && (end <= sel || used+height(end) <= room); end++ {
		used += height(end)
		for used > room && first < min(end, sel) {
			used -= height(first)
			first++
		}
	}
	marked := v.query != "" || m.opts.UpdatedFrom == ""
	for i := first; i < end; i++ {
		if !marked && !updater.Newer(rows[i].Version, m.opts.UpdatedFrom) {
			marked = true
			if i > 0 {
				out = append(out, st.dim.Render(i18n.F("  ── You updated from %s ──", m.opts.UpdatedFrom)))
			}
		}
		out = append(out, line(i))
	}
	if n := len(rows) - end; n > 0 {
		out = append(out, st.hit(hitMove, len(rows)-1, false)+st.dim.Render(i18n.F("  ↓ %d more", n)))
	}
	return out
}

func (v *changelogView) hint() string {
	switch {
	case v.page != nil:
		return i18n.T("↑/↓ to scroll · esc to go back")
	case v.query != "":
		return i18n.T("↑/↓ to select · enter to read · esc to clear")
	}
	return i18n.T("↑/↓ to select · enter to read · esc to close")
}

// announcement is one of the setting companyAnnouncements.
func announcement(st *styles, text string) string {
	return "  " + st.yellow.Render(i18n.T("Announcement: ")) + termtext.Printable(strings.ReplaceAll(strings.TrimSpace(text), "\n", " ")) + "\n\n"
}

// updateNotice is what the first start after an update says.
func updateNotice(st *styles, from, version string) string {
	rels := changelog.Between(changelog.Releases(), from, version)
	what := releaseSummary(rels...)
	if what == "" {
		return ""
	}
	return "  " + i18n.F("Updated from %s: %s", from, what) + "\n" + st.dim.Render("  "+i18n.T("/changelog for details")) + "\n\n"
}

// releaseSummary is changelog.Summary in the language of the interface.
func releaseSummary(rs ...changelog.Release) string {
	n := changelog.Counts(rs...)
	var parts []string
	for k, said := range []string{
		i18n.N(n[0], "%d feature", "%d features"), i18n.N(n[1], "%d fix", "%d fixes"),
		i18n.N(n[2], "%d security fix", "%d security fixes"), i18n.N(n[3], "%d other change", "%d other changes"),
	} {
		if n[k] > 0 {
			parts = append(parts, said)
		}
	}
	return strings.Join(parts, ", ")
}
