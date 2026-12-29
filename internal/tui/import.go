package tui

// /import: what the person set up for Claude Code, Codex, Gemini CLI or Cursor, to mark and
// bring over. After Claude Code's documentation of /import.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/importing"
)

// importView is the open list.
type importView struct {
	_     [0]func()
	found *importing.Found
	on    map[*importing.Item]bool
	sel   int
	// asks: enter was typed, and these would replace what is there.
	asks []string
}

func (m *model) importCommand(args string) tea.Cmd {
	sources, dry, yes, err := importing.Words(strings.Fields(args))
	if m.opts.RemoteServer {
		err = errs.Errorf("The agent works on another computer; run onlybash import there.")
	}
	if err != nil {
		m.sessionReply("/import", err.Error(), true)
		return nil
	}
	v := &importView{found: importing.Scan(importing.Here(projectDir(&m.opts)), sources...), on: map[*importing.Item]bool{}}
	for _, it := range v.found.Items {
		v.on[it] = importing.New(it)
	}
	switch {
	case dry || len(v.on) == 0:
		m.sessionReply("/import", v.found.Text, false)
	case yes:
		return m.importMarked(v)
	default:
		m.info = &infoSheet{tabs: []string{i18n.T("Import")}, imports: v}
		m.menuOpen, m.mentionOpen = false, false
	}
	return nil
}

func (m *model) importMarked(v *importView) tea.Cmd {
	m.info = nil
	text, ok := v.found.Import(func(it *importing.Item) bool { return v.on[it] })
	// The list showed only as much of this as there was room for.
	var out []string
	for _, l := range strings.Split(v.found.Rest, "\n") {
		if strings.HasPrefix(l, "Left out: ") {
			out = append(out, l)
		}
	}
	if text = strings.TrimSpace(text); text == "" {
		text = i18n.T("Nothing was imported.")
	}
	if len(out) > 0 {
		text += "\n\n" + strings.Join(out, "\n")
	}
	m.sessionReply("/import", text, !ok)
	return tea.Batch(m.loadSkills(false), m.loadMCP(false, false)) // for the menu, and /mcp enable
}

func (m *model) handleImportKey(key string) tea.Cmd {
	v := m.info.imports
	items := v.found.Items
	if v.asks != nil {
		if key == "y" {
			return m.importMarked(v)
		}
		v.asks = nil
		return nil
	}
	switch key {
	case "esc", "ctrl+c", "q":
		m.info = nil
	case "up", "k":
		v.sel = max(0, v.sel-1)
	case "down", "j":
		v.sel = min(len(items)-1, v.sel+1)
	case " ":
		v.on[items[v.sel]] = !v.on[items[v.sel]]
	case "enter":
		for _, it := range items {
			if v.on[it] && it.Replaces {
				v.asks = append(v.asks, "  "+it.Title)
			}
		}
		if v.asks == nil {
			return m.importMarked(v)
		}
	}
	return nil
}

func (v *importView) hint() string {
	if v.asks != nil {
		return i18n.T("y to replace · any other key to go back")
	}
	return i18n.T("↑/↓ · space to mark · enter to import · esc to close")
}

func (m *model) importTab(room int) (out []string) {
	v := m.info.imports
	if v.asks != nil {
		return append([]string{i18n.T("Replace what is there now?"), ""}, v.asks...)
	}
	items := v.found.Items
	from, to := window(v.sel, len(items), max(3, room-8))
	for i := from; i < to; i++ {
		line := "  [ ] " + items[i].Title
		if v.on[items[i]] {
			line = "  [✔] " + items[i].Title
		}
		if i == v.sel {
			line = m.styles.cyan.Render("❯" + line[1:])
		}
		out = append(out, m.styles.hit(hitSpace, i, i == v.sel)+line)
	}
	// Below: what the selected one is, and what was left out.
	return append(out, m.styles.dim.Render("\n"+items[v.sel].Lines+"\n\n"+v.found.Rest))
}

// newcomerLine is for the first start of a person who has Claude Code.
var newcomerLine = i18n.Mark("You have settings of Claude Code. /import claude lists what it can bring over; its files stay as they are.")
