package tui

// The tabs of the /plugin panel, laid out as Claude Code's: Discover,
// Installed, Marketplaces, Errors and Stats, with a details page behind each row.
//
//	  Plugins   Discover   Installed   Marketplaces   Errors   Stats
//
//	  ╭──────────────────────────────────────╮
//	  │ ⌕ Search…                            │
//	  ╰──────────────────────────────────────╯
//
//	  ❯ fmt · team · ✔ enabled
//	    Formats what changed

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/plugins"
)

const (
	tabDiscover = iota
	tabInstalled
	tabMarkets
	tabErrors
	tabStats
	pluginTabCount
)

var pluginTabNames = [pluginTabCount]string{i18n.Mark("Discover"), i18n.Mark("Installed"), i18n.Mark("Marketplaces"), i18n.Mark("Errors"), i18n.Mark("Stats")}

// pluginRow is one thing the cursor can stand on in a list.
type pluginRow struct {
	kind  string // "offer", "plugin", "off" (the folded disabled ones), "add", "market", "suggested", "error", "skill"
	id    string
	title string
	mark  string // the state after the title, styled
	about string
	warn  []string
}

// pluginChoice is one line of a details page.
type pluginChoice struct {
	label string
	do    func() tea.Cmd
}

func (s *pluginSheet) installed(id string) *config.PluginStatus {
	for i := range s.list {
		if s.list[i].ID == id {
			return &s.list[i]
		}
	}
	return nil
}

func (s *pluginSheet) market(name string) *config.PluginMarket {
	for i := range s.shops {
		if s.shops[i].Name == name {
			return &s.shops[i]
		}
	}
	return nil
}

func (s *pluginSheet) goTab(tab int) {
	s.tab, s.cursor, s.query, s.page, s.ask, s.adding = (tab+pluginTabCount)%pluginTabCount, 0, "", "", "", false
	s.note, s.failed = "", false
}

// rows are what the open tab lists, with the search applied.
func (s *pluginSheet) rows(st *styles) (out []pluginRow) {
	query := strings.ToLower(s.query)
	hit := func(texts ...string) bool {
		return query == "" || strings.Contains(strings.ToLower(strings.Join(texts, "\n")), query)
	}
	switch s.tab {
	case tabDiscover:
		for i := range s.list {
			if p := &s.list[i]; !p.Installed && hit(p.ID) {
				name, market, _ := strings.Cut(p.ID, "@")
				out = append(out, pluginRow{kind: "offer", id: p.ID, title: name, mark: st.dim.Render(" · "+market+" · ") + st.yellow.Render(i18n.T("suggested by this project"))})
			}
		}
		for i := range s.shops {
			for _, o := range s.shops[i].Offers {
				if s.installed(o.ID) == nil && hit(o.ID, o.Description) {
					out = append(out, pluginRow{kind: "offer", id: o.ID, title: o.Name, mark: st.dim.Render(" · " + o.Market), about: o.Description})
				}
			}
		}
	case tabInstalled:
		var off []pluginRow
		for i := range s.list {
			p := &s.list[i]
			if !p.Installed || !hit(p.ID, p.Description) {
				continue
			}
			name, market, _ := strings.Cut(p.ID, "@")
			row := pluginRow{kind: "plugin", id: p.ID, title: name, about: p.Description, mark: st.dim.Render(" · " + market + " · ")}
			switch {
			case p.Enabled:
				row.mark += st.green.Render("✔ " + i18n.T("enabled"))
			case len(p.Problems) > 0:
				row.mark += st.red.Render("✘ " + i18n.T("failed to load"))
			default:
				row.mark += st.dim.Render("◯ " + i18n.T("disabled"))
			}
			open := 0
			for _, o := range p.Options {
				if o.Missing {
					open++
				}
			}
			if open > 0 {
				row.warn = append(row.warn, i18n.N(open, "%d option to fill in: enter, then Configure options", "%d options to fill in: enter, then Configure options"))
			}
			if n := len(p.Problems); n > 0 {
				row.warn = append(row.warn, i18n.N(n, "%d problem: see the Errors tab", "%d problems: see the Errors tab"))
			}
			if p.Enabled || len(p.Problems) > 0 {
				out = append(out, row)
			} else {
				off = append(off, row)
			}
		}
		if len(off) > 0 {
			sign := "▸"
			if s.showOff || query != "" {
				sign = "▾"
			}
			if query == "" {
				out = append(out, pluginRow{kind: "off", title: sign + " " + i18n.F("Disabled (%d)", len(off))})
			}
			if sign == "▾" {
				out = append(out, off...)
			}
		}
	case tabMarkets:
		out = append(out, pluginRow{kind: "add", title: "+ " + i18n.T("Add Marketplace")})
		for i := range s.shops {
			k, have := &s.shops[i], 0
			for j := range s.list {
				if s.list[j].Installed && strings.HasSuffix(s.list[j].ID, "@"+k.Name) {
					have++
				}
			}
			row := pluginRow{kind: "market", id: k.Name, title: "● " + k.Name, about: k.Source + "\n" +
				i18n.F("%d available · %d installed · Updated %s", len(k.Offers), have, k.UpdatedAt.Local().Format("2006-01-02"))}
			if n := len(k.Problems); n > 0 {
				row.warn = []string{i18n.N(n, "%d problem: see the Errors tab", "%d problems: see the Errors tab")}
			}
			out = append(out, row)
		}
		for _, name := range sortedNames(s.markets) {
			out = append(out, pluginRow{kind: "suggested", id: name, title: "○ " + plugins.Clean(name), mark: st.yellow.Render(i18n.T(" suggested by this project")), about: s.markets[name]})
		}
	case tabErrors:
		for i := range s.list {
			for _, x := range s.list[i].Problems {
				out = append(out, pluginRow{kind: "error", id: s.list[i].ID, title: s.list[i].ID, warn: []string{x}})
			}
		}
		for i := range s.shops {
			for _, x := range s.shops[i].Problems {
				out = append(out, pluginRow{kind: "error", title: i18n.F("%s (marketplace)", s.shops[i].Name), warn: []string{plugins.Clean(x)}})
			}
		}
	}
	if s.tab == tabStats {
		out = s.costRows(st)
	}
	if query != "" { // a hit in the name before one in the description
		var first, rest []pluginRow
		for _, r := range out {
			if strings.Contains(strings.ToLower(r.title), query) {
				first = append(first, r)
			} else {
				rest = append(rest, r)
			}
		}
		out = append(first, rest...)
	}
	return out
}

func sortedNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// pluginTabKey is a key on a list or a details page.
func (m *model) pluginTabKey(s *pluginSheet, msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if s.adding {
		return m.pluginAddKey(s, msg)
	}
	if s.page != "" {
		choices := m.pluginChoices(s)
		switch key {
		case "up", "k":
			s.menu = max(0, s.menu-1)
		case "down", "j":
			s.menu = min(len(choices)-1, s.menu+1)
		case "enter":
			return choices[min(s.menu, len(choices)-1)].do()
		case "esc", "left":
			if s.ask != "" {
				s.ask, s.menu = "", 0
			} else {
				s.page, s.menu = "", 0
			}
		case "ctrl+c":
			m.pluginPanel = nil
		}
		return nil
	}
	rows := s.rows(m.styles)
	s.cursor = min(s.cursor, max(0, len(rows)-1))
	var row pluginRow
	if len(rows) > 0 {
		row = rows[s.cursor]
	}
	searches := s.tab == tabDiscover || s.tab == tabInstalled
	switch key {
	case "ctrl+c":
		m.pluginPanel = nil
		return nil
	case "esc":
		if s.query != "" {
			s.query, s.cursor = "", 0
			return nil
		}
		m.pluginPanel = nil
		return nil
	case "tab", "right":
		s.goTab(s.tab + 1)
		return nil
	case "shift+tab", "left":
		s.goTab(s.tab - 1)
		return nil
	case "up":
		s.cursor = max(0, s.cursor-1)
		return nil
	case "down":
		s.cursor = min(max(0, len(rows)-1), s.cursor+1)
		return nil
	case "pgup":
		s.cursor = max(0, s.cursor-5)
		return nil
	case "pgdown":
		s.cursor = min(max(0, len(rows)-1), s.cursor+5)
		return nil
	case "backspace":
		if r := []rune(s.query); len(r) > 0 {
			s.query, s.cursor = string(r[:len(r)-1]), 0
		}
		return nil
	case "ctrl+u":
		s.query, s.cursor = "", 0
		return nil
	case "enter":
		s.note, s.failed = "", false
		switch row.kind {
		case "offer":
			scope := config.PluginScopeUser
			if s.installed(row.id) != nil { // the project suggests it
				scope = config.PluginScopeProject
			}
			return m.pluginStage(s, row.id, scope, false)
		case "plugin", "market":
			s.page, s.menu = row.id, 0
		case "off":
			s.showOff = !s.showOff
		case "add":
			s.adding, s.text = true, nil
		case "suggested":
			return m.pluginMarketAdd(s, s.markets[row.id])
		case "error":
			if p := s.installed(row.id); p != nil && p.Installed {
				s.goTab(tabInstalled)
				s.page = row.id
			}
		case "skill":
			return m.openCostlySkill(s, row.id)
		}
		return nil
	case " ":
		if row.kind == "off" {
			s.showOff = !s.showOff
			return nil
		}
		if row.kind == "plugin" {
			return m.pluginSwitch(s, row.id, !s.installed(row.id).Enabled)
		}
	case "u":
		if row.kind == "market" {
			return m.pluginMarketUpdate(s, row.id)
		}
	case "r":
		if row.kind == "market" {
			s.page, s.menu, s.ask = row.id, 0, "remove"
			return nil
		}
	}
	if searches && (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) && !msg.Alt {
		for _, r := range msg.Runes {
			if r >= ' ' {
				s.query += string(r)
			}
		}
		s.query, s.cursor = strings.TrimLeft(s.query, " "), 0
	}
	return nil
}

// pluginAddKey types the source of a new marketplace.
func (m *model) pluginAddKey(s *pluginSheet, msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		s.adding = false
	case "enter":
		if src := strings.TrimSpace(string(s.text)); src != "" {
			s.adding = false
			return m.pluginMarketAdd(s, src)
		}
	case "backspace":
		s.text = s.text[:max(0, len(s.text)-1)]
	case "ctrl+u":
		s.text = nil
	default:
		if (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) && !msg.Alt {
			for _, r := range msg.Runes {
				if r >= ' ' {
					s.text = append(s.text, r)
				}
			}
		}
	}
	return nil
}

func (m *model) pluginMarketAdd(s *pluginSheet, src string) tea.Cmd {
	dir := projectDir(&m.opts)
	return m.pluginFetch(s, i18n.F("Adding %s…", plugins.Clean(src)), func(ctx context.Context) (string, error) {
		k, err := config.PluginStore().AddMarketplace(ctx, src, dir)
		if err != nil {
			return "", err
		}
		return i18n.F("Added the marketplace %s. Its plugins are on the Discover tab.", k.Name), nil
	})
}

func (m *model) pluginMarketUpdate(s *pluginSheet, name string) tea.Cmd {
	return m.pluginFetch(s, i18n.F("Updating %s…", plugins.Clean(name)), func(ctx context.Context) (string, error) {
		return i18n.F("Updated the marketplace %s", plugins.Clean(name)), config.PluginStore().UpdateMarketplace(ctx, name)
	})
}

func (m *model) pluginMarketRemove(s *pluginSheet, name string) tea.Cmd {
	s.busy = i18n.T("Removing…")
	return m.pluginAction(s, func(ctx context.Context) (string, error) {
		return i18n.F("Removed the marketplace %s", plugins.Clean(name)), config.PluginStore().RemoveMarketplace(ctx, name)
	})
}

// pluginFetch is an action that esc can stop.
func (m *model) pluginFetch(s *pluginSheet, busy string, work func(context.Context) (string, error)) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	s.busy, s.cancel = busy, cancel
	return m.pluginAction(s, func(context.Context) (string, error) {
		defer cancel()
		return work(ctx)
	})
}

// pluginChoices are the lines of the open details page.
func (m *model) pluginChoices(s *pluginSheet) (out []pluginChoice) {
	id := s.page
	add := func(label string, do func() tea.Cmd) { out = append(out, pluginChoice{label, do}) }
	back := func(label string) {
		add(label, func() tea.Cmd { s.page, s.ask, s.menu = "", "", 0; return nil })
	}
	leave := func() { s.page, s.ask, s.menu = "", "", 0 }
	if s.tab == tabMarkets {
		if s.ask == "remove" {
			add(i18n.F("Remove %s", plugins.Clean(id)), func() tea.Cmd { leave(); return m.pluginMarketRemove(s, id) })
			back(i18n.T("Keep it"))
			return out
		}
		add(i18n.T("Browse plugins"), func() tea.Cmd { s.goTab(tabDiscover); s.query = "@" + id; return nil })
		add(i18n.T("Update marketplace"), func() tea.Cmd { leave(); return m.pluginMarketUpdate(s, id) })
		add(i18n.T("Remove marketplace"), func() tea.Cmd { s.ask, s.menu = "remove", 0; return nil })
		back(i18n.T("Back to marketplaces"))
		return out
	}
	p := s.installed(id)
	if p == nil || !p.Installed {
		back(i18n.T("Back to plugin list"))
		return out
	}
	dir := projectDir(&m.opts)
	uninstall := func() tea.Cmd {
		leave()
		s.busy = i18n.T("Uninstalling…")
		return m.pluginAction(s, func(ctx context.Context) (string, error) {
			_, err := config.UninstallPlugin(ctx, dir, config.PluginScope(dir, id), id, false)
			return i18n.F("Uninstalled %s", id), err
		})
	}
	if s.ask == "uninstall" {
		add(i18n.T("Disable for me"), func() tea.Cmd {
			leave()
			s.busy = i18n.T("Saving…")
			return m.pluginAction(s, func(ctx context.Context) (string, error) {
				return i18n.F("Disabled %s for you in this project", id), config.SetPluginEnabled(ctx, dir, config.PluginScopeLocal, id, false)
			})
		})
		add(i18n.T("Uninstall for everyone"), uninstall)
		back(i18n.T("Back to plugin list"))
		return out
	}
	if p.Enabled {
		add(i18n.T("Disable plugin"), func() tea.Cmd { leave(); return m.pluginSwitch(s, id, false) })
	} else {
		add(i18n.T("Enable plugin"), func() tea.Cmd { leave(); return m.pluginSwitch(s, id, true) })
	}
	add(i18n.T("Update now"), func() tea.Cmd { leave(); return m.pluginStage(s, id, "", true) })
	if len(p.Options) > 0 {
		add(i18n.T("Configure options"), func() tea.Cmd { leave(); return m.pluginConfigure(s, id) })
	}
	add(i18n.T("Uninstall"), func() tea.Cmd {
		if config.PluginScope(dir, id) == config.PluginScopeProject {
			s.ask, s.menu = "uninstall", 0
			return nil
		}
		return uninstall()
	})
	back(i18n.T("Back to plugin list"))
	return out
}

// pluginInstallChoices end the review of a fetched plugin.
func (m *model) pluginInstallChoices(s *pluginSheet) (labels, scopes []string) {
	if s.scope == "" {
		return []string{"Update now", "Back to plugin list"}, []string{"", "back"}
	}
	labels, scopes = []string{"Install for you (user scope)"}, []string{config.PluginScopeUser}
	if projectDir(&m.opts) != "" {
		labels = append(labels, "Install for all collaborators on this repository (project scope)", "Install for you, in this repo only (local scope)")
		scopes = append(scopes, config.PluginScopeProject, config.PluginScopeLocal)
	}
	return append(labels, "Back to plugin list"), append(scopes, "back")
}

func (s *pluginSheet) problems() (n int) {
	for i := range s.list {
		n += len(s.list[i].Problems)
	}
	for i := range s.shops {
		n += len(s.shops[i].Problems)
	}
	return n
}

func (m *model) renderPluginTabBar(b *textBuilder, s *pluginSheet, width int) {
	st := m.styles
	bar := "  " + st.accent.Render(i18n.T("Plugins")) + "  "
	for i, name := range pluginTabNames {
		if n := s.problems(); i == tabErrors && n > 0 {
			name = fmt.Sprintf("%s (%d)", i18n.Look(name), n)
		}
		bar += tabLabel(st, i18n.Look(name), i == s.tab) + " "
	}
	if lipgloss.Width(bar) > width { // no room for the title
		bar = " " + strings.TrimPrefix(bar, "  "+st.accent.Render(i18n.T("Plugins"))+"  ")
	}
	b.WriteString(bar + "\n\n")
}

func writeChoices(b *textBuilder, st *styles, width, at int, labels []string) {
	for i, l := range labels {
		l = truncate(l, max(10, width-6))
		b.WriteString(st.hit(hitEnter, i, i == at))
		if i == at {
			b.WriteString("  " + st.cyan.Render("❯ "+l) + "\n")
		} else {
			b.WriteString("    " + l + "\n")
		}
	}
}

// renderPluginTab draws the open tab or details page and returns its hint.
func (m *model) renderPluginTab(b *textBuilder, s *pluginSheet, width int) string {
	st := m.styles
	if s.adding {
		b.WriteString("  " + st.bold.Render(i18n.T("Add Marketplace")) + "\n\n  " + i18n.T("Enter marketplace source:") + "\n")
		for _, x := range []string{i18n.T("owner/repo (GitHub)"), "https://example.com/repo.git", "./path/to/marketplace"} {
			b.WriteString("  " + st.dim.Render("  · "+x) + "\n")
		}
		for i, l := range hardWrap(string(s.text)+"▏", max(20, width-6)) {
			mark := "  "
			if i == 0 {
				mark = "\n  " + st.cyan.Render("❯")
			}
			b.WriteString(mark + " " + l + "\n")
		}
		return i18n.T("enter to add · esc to cancel")
	}
	if s.page != "" {
		m.renderPluginPage(b, s, width)
		return i18n.T("↑/↓ to navigate · enter to select · esc to go back")
	}
	rows := s.rows(st)
	at := min(s.cursor, max(0, len(rows)-1))
	if s.tab == tabDiscover || s.tab == tabInstalled {
		renderPluginSearch(b, st, s.query, width, m.height >= 24)
	}
	if s.tab == tabStats && s.summary != "" {
		for _, l := range wrapText(s.summary, max(20, width-4)) {
			b.WriteString("  " + st.dim.Render(l) + "\n")
		}
		b.WriteString("\n")
	}
	if len(rows) == 0 && !s.unread {
		b.WriteString("  " + st.dim.Render(truncate(s.empty(), max(20, width-4))) + "\n")
	}
	room, first := max(6, m.pluginRows()-4), 0
	blocks := make([][]string, len(rows))
	for i := range rows {
		blocks[i] = rows[i].lines(st, width, i == at)
		for k := range blocks[i] {
			blocks[i][k] = st.hit(hitEnter, i, i == at) + blocks[i][k]
		}
	}
	for used, i := 0, min(at, len(rows)-1); i >= 0; i-- { // the last rows that still fit, up to the cursor's
		if used += len(blocks[i]) + 1; used > room && i < at {
			first = i + 1
			break
		}
	}
	if first > 0 {
		b.WriteString(st.hit(hitMove, 0, false) + "  " + st.dim.Render(i18n.F("↑ %d more above", first)) + "\n")
	}
	used, last := 0, first
	for ; last < len(rows); last++ {
		if used += len(blocks[last]) + 1; used > room+1 && last > at {
			break
		}
		if last > first {
			b.WriteString("\n")
		}
		b.WriteString(strings.Join(blocks[last], "\n") + "\n")
	}
	if last < len(rows) {
		b.WriteString(st.hit(hitMove, len(rows)-1, false) + "  " + st.dim.Render(i18n.F("↓ %d more below", len(rows)-last)) + "\n")
	}
	kind := ""
	if len(rows) > 0 {
		kind = rows[at].kind
	}
	if width < 80 {
		switch kind {
		case "offer":
			return i18n.T("enter for details · tab for the next tab · esc to close")
		case "plugin":
			return i18n.T("space to toggle · enter for details · esc to close")
		case "market":
			return i18n.T("enter to select · u update · r remove · esc to close")
		}
	}
	switch kind {
	case "offer":
		return i18n.T("type to search · enter for details · tab for the next tab · esc to close")
	case "plugin":
		return i18n.T("space to toggle · enter for details · tab for the next tab · esc to close")
	case "off":
		return i18n.T("enter to show or hide · tab for the next tab · esc to close")
	case "market":
		return i18n.T("enter to select · u to update · r to remove · esc to close")
	case "skill":
		return i18n.T("enter to turn it off · tab for the next tab · esc to close")
	case "add", "suggested":
		return i18n.T("enter to add · tab for the next tab · esc to close")
	}
	return i18n.T("tab for the next tab · esc to close")
}

func (s *pluginSheet) empty() string {
	if s.query != "" {
		return i18n.T("No plugins match your search")
	}
	switch s.tab {
	case tabDiscover:
		if len(s.shops) == 0 {
			return i18n.T("No marketplaces yet. Add one on the Marketplaces tab, such as anthropics/claude-plugins-official")
		}
		return i18n.T("Every plugin of your marketplaces is installed")
	case tabInstalled:
		return i18n.T("No plugins. /plugin install ./folder, owner/repo or name@marketplace")
	}
	if s.tab == tabStats {
		switch {
		case s.costs == nil && s.summary != "":
			return ""
		case s.costs == nil:
			return i18n.T("Reading…")
		}
		return i18n.T("No skills of your own, so there is nothing to turn off.")
	}
	return i18n.T("No plugin errors")
}

func renderPluginSearch(b *textBuilder, st *styles, query string, width int, box bool) {
	text, w := st.dim.Render(i18n.T("⌕ Search…")), max(20, width-6)
	if query != "" {
		text = "⌕ " + truncate(query, w-6) + "▏"
	}
	if !box {
		b.WriteString("  " + text + "\n\n")
		return
	}
	line := strings.Repeat("─", w)
	pad := strings.Repeat(" ", max(0, w-1-lipgloss.Width(text)))
	b.WriteString("  " + st.dim.Render("╭"+line+"╮") + "\n  " + st.dim.Render("│") + " " + text + pad + st.dim.Render("│") + "\n  " + st.dim.Render("╰"+line+"╯") + "\n\n")
}

func (r *pluginRow) lines(st *styles, width int, on bool) []string {
	title := truncate(r.title, max(10, width-6-lipgloss.Width(r.mark)))
	out := []string{"    " + title + r.mark}
	if on {
		out[0] = "  " + st.cyan.Render("❯ "+title) + r.mark
	}
	if r.about != "" {
		for _, l := range strings.Split(r.about, "\n") {
			out = append(out, "      "+st.dim.Render(truncate(l, max(10, width-8))))
		}
	}
	for _, x := range r.warn {
		lines := []string{truncate(x, max(10, width-10))}
		if r.kind == "error" {
			lines = wrapText(x, max(20, width-10))
		}
		for i, l := range lines {
			sign := "  "
			if i == 0 {
				sign = "⚠ "
			}
			out = append(out, "      "+st.yellow.Render(sign+l))
		}
	}
	return out
}

// renderPluginPage is the details of an installed plugin or a marketplace.
func (m *model) renderPluginPage(b *textBuilder, s *pluginSheet, width int) {
	st := m.styles
	field := func(name, value string) {
		if value == "" {
			return
		}
		lines := wrapText(name+": "+value, max(20, width-4))
		if most := max(1, (m.height-22)/4); len(lines) > most { // the choices below stay on screen
			lines = lines[:most]
			lines[most-1] = strings.TrimSuffix(truncate(lines[most-1], max(20, width-6)), "…") + "…"
		}
		for i, l := range lines {
			if i == 0 {
				l = st.bold.Render(name+":") + strings.TrimPrefix(l, name+":")
			}
			b.WriteString("  " + l + "\n")
		}
	}
	para := func(text string) {
		if text == "" {
			return
		}
		b.WriteString("\n")
		lines := wrapText(text, max(20, width-4))
		for _, l := range lines[:min(3, len(lines))] {
			b.WriteString("  " + l + "\n")
		}
		b.WriteString("\n")
	}
	var labels []string
	for _, c := range m.pluginChoices(s) {
		labels = append(labels, c.label)
	}
	if s.tab == tabMarkets {
		if k := s.market(s.page); k != nil {
			b.WriteString("  " + st.bold.Render(k.Name) + "\n  " + st.dim.Render(truncate(k.Source, max(10, width-4))) + "\n")
			para(k.Description)
			field(i18n.T("Available"), i18n.N(len(k.Offers), "%d plugin", "%d plugins"))
			field(i18n.T("Updated"), k.UpdatedAt.Local().Format("2006-01-02 15:04"))
		}
		if s.ask == "remove" {
			b.WriteString("\n  " + i18n.T("Remove this marketplace?") + "\n")
		}
	} else if p := s.installed(s.page); p != nil {
		name, market, _ := strings.Cut(p.ID, "@")
		b.WriteString("  " + st.bold.Render(name) + st.dim.Render(" @ "+market) + "\n")
		para(p.Description)
		own := func(list []string) string {
			return strings.ReplaceAll(", "+strings.Join(list, ", "), ", "+name+":", ", ")[2:]
		}
		field("Version", p.Version)
		field(i18n.T("Status"), map[bool]string{true: i18n.T("Enabled"), false: i18n.T("Disabled")}[p.Enabled])
		field(i18n.T("Decided by"), p.Reason)
		field(i18n.T("Source"), plugins.Clean(p.Source))
		field(i18n.T("Skills"), own(p.Skills))
		field(i18n.T("Agents"), own(p.Agents))
		field(i18n.T("MCP servers"), strings.Join(p.Servers, ", "))
		field(i18n.T("Language servers"), strings.Join(p.Languages, ", "))
		field(i18n.T("Output styles"), own(p.Styles))
		field(i18n.T("Themes"), own(p.Themes))
		field(i18n.T("Workflows"), strings.Join(p.Workflows, ", "))
		field(i18n.T("Monitors"), strings.Join(p.Monitors, ", "))
		field(i18n.T("Programs (bin/)"), strings.Join(p.Programs, ", "))
		if p.Hooks > 0 {
			field(i18n.T("Hooks"), i18n.N(p.Hooks, "%d file", "%d files"))
		}
		for _, x := range p.Problems {
			for _, l := range wrapText("⚠ "+x, max(20, width-4)) {
				b.WriteString("  " + st.yellow.Render(l) + "\n")
			}
		}
		if s.ask == "uninstall" {
			b.WriteString("\n  " + i18n.T("This project's settings enable it for everyone who works here.") + "\n")
		}
	}
	b.WriteString("\n")
	writeChoices(b, st, width, s.menu, labels)
}
