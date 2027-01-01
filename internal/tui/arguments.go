package tui

// The list of what can follow a command, above the prompt, as Claude Code
// has it: "/effort " lists the levels and what each is for. No row is marked
// until an arrow key marks one, so that Enter still sends what is typed.

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
)

type argument struct {
	word, about string
	faint       bool // it has no effect of its own here
}

// arguments are the rows for a command.
type arguments struct {
	rows []argument
	note string   // what is not in the rows, and why
	gone []string // the words that note is about
}

// argumentsOf has the commands with such a list. It is called for every
// drawing, so it reads no files.
var argumentsOf = map[string]func(m *model) arguments{
	"/effort": (*model).effortArguments,
}

// argumentTyped is the command in the prompt and the word begun behind it. ok
// is false when anything else is there: a command without such a list, or a
// word that the command menu is for ("/goal /st").
func (m *model) argumentTyped() (name, word string, ok bool) {
	v := m.input.Value()
	if m.opts.DisableSlashCommands || m.shellMode || len(m.pasteHead)+len(m.pasteTail) > 0 || m.input.Position() != len([]rune(v)) {
		return "", "", false
	}
	typed, rest, ok := strings.Cut(v, " ")
	rest = strings.TrimLeft(rest, " ")
	if !ok || !strings.HasPrefix(typed, "/") || strings.HasPrefix(rest, "/") || strings.ContainsAny(rest, " \t\n") || hasCommand(m.skillCmds, typed) {
		return "", "", false
	}
	name = fullCommandName(typed)
	return name, rest, argumentsOf[name] != nil
}

// argumentList is the list for what is typed, with the rows that go on from
// it: empty once a word is there in full.
func (m *model) argumentList() (out arguments) {
	name, word, ok := m.argumentTyped()
	if !ok {
		return out
	}
	all, word := argumentsOf[name](m), strings.ToLower(word)
	for _, r := range all.rows {
		if r.word == word {
			return arguments{}
		}
		if strings.HasPrefix(r.word, word) {
			out.rows = append(out.rows, r)
		}
	}
	for _, g := range all.gone {
		if strings.HasPrefix(g, word) {
			out.note = all.note
		}
	}
	return out
}

func (a *arguments) empty() bool { return len(a.rows) == 0 && a.note == "" }

// openArguments opens the list, or closes it when there is nothing to show.
func (m *model) openArguments() {
	name, _, ok := m.argumentTyped()
	if ok && name == "/effort" && !m.menuOpen {
		m.opts.SavedEffort = m.opts.SavedEffort.WithLimits()
	}
	list := m.argumentList()
	if m.menuOpen = !list.empty(); m.menuOpen && m.menuFor != m.input.Value() {
		m.menuFor, m.menuSel = m.input.Value(), -1
	}
}

// argumentsOpen reports that the open menu is a list of arguments.
func (m *model) argumentsOpen() bool {
	_, _, ok := m.argumentTyped()
	return ok && m.menuOpen
}

// argumentKey handles a key while the list is open. done is false for a key
// that goes on to mean what it means without the list.
func (m *model) argumentKey(key string) (done bool) {
	if !m.argumentsOpen() {
		return false
	}
	rows := m.argumentList().rows
	n := len(rows)
	if n == 0 {
		if key == "enter" {
			m.menuOpen = false
		}
		return key == "up" || key == "down" || key == "tab"
	}
	switch key {
	case "down":
		m.menuSel = (m.menuSel + 1) % n
	case "up":
		if m.menuSel--; m.menuSel < 0 {
			m.menuSel = n - 1
		}
	case "tab", "enter":
		if key == "tab" || m.menuSel >= 0 {
			typed, _, _ := strings.Cut(m.input.Value(), " ")
			v := typed + " " + rows[min(max(0, m.menuSel), n-1)].word
			m.editRow(v, len([]rune(v)))
		}
		m.menuOpen = false
		return key == "tab" // Enter goes on to send it
	default:
		return false
	}
	return true
}

// Claude Code's measures: five lines at most, two of them for one row.
const argumentLines = 5

// drawArguments draws the list. The marked row has two rows before it where
// there is room.
func (m *model) drawArguments(width int) string {
	list, st := m.argumentList(), m.styles
	names := 0
	for _, r := range list.rows {
		names = max(names, lipgloss.Width(r.word))
	}
	blocks := make([][]string, len(list.rows))
	for i, r := range list.rows {
		blocks[i] = twoLines(r.about, max(10, width-names-9))
	}
	start, end := 0, 0
	if len(blocks) > 0 {
		sel := max(0, min(m.menuSel, len(blocks)-1))
		start, end = sel, sel+1
		room := argumentLines - len(blocks[sel])
		back := func(least int) {
			for start > least && len(blocks[start-1]) <= room {
				start--
				room -= len(blocks[start])
			}
		}
		back(max(0, sel-2))
		for end < len(blocks) && len(blocks[end]) <= room {
			room -= len(blocks[end])
			end++
		}
		if end == len(blocks) {
			back(0)
		}
	}
	var b textBuilder
	for i := start; i < end; i++ {
		r, on := list.rows[i], i == m.menuSel
		for j, text := range blocks[i] {
			head := strings.Repeat(" ", names+7)
			if j == 0 {
				head = "    " + r.word + strings.Repeat(" ", names-lipgloss.Width(r.word)+3)
				if on {
					head = "  ❯ " + head[4:]
				}
			}
			b.WriteString(st.hit(hitEnter, i, on))
			switch line := head + text; {
			case on && r.faint && j == 0:
				b.WriteString("  " + st.accent.Render("❯") + " " + st.dim.Render(strings.TrimPrefix(line, "  ❯ ")))
			case on && !r.faint:
				b.WriteString(st.accent.Render(line))
			default:
				b.WriteString(st.dim.Render(line))
			}
			b.WriteString("\n")
		}
	}
	if list.note != "" {
		for _, l := range twoLines(list.note, max(10, width-6)) {
			b.WriteString("    " + st.dim.Render(l) + "\n")
		}
	}
	return b.String()
}

// twoLines breaks text after a word; what the second line has no room for is
// left out.
func twoLines(text string, width int) []string {
	first, _, more := strings.Cut(ansi.Wordwrap(text, width, ""), "\n")
	if !more {
		return []string{first}
	}
	return []string{first, ansi.Truncate(strings.TrimSpace(strings.TrimPrefix(text, first)), width, "…")}
}

// effortArguments are the levels as the slider has them, and the words that
// it has other places for.
func (m *model) effortArguments() (out arguments) {
	id, provider := m.currentModelName(), m.provider
	if e := m.viewedEntry(); e != nil && e.Provider != "" {
		provider = e.Provider
	}
	levels, takenAs, above := m.effortLevels(provider, id)
	for i, l := range levels {
		r := argument{word: l, about: aboutEffort(l)}
		if takenAs[i] != l {
			r.faint, r.about = true, i18n.F("%s runs as %s on this model.", l, takenAs[i])
		}
		out.rows = append(out.rows, r)
	}
	if limit := m.opts.SavedEffort.Cap(id); limit != "" {
		out.note, out.gone = aboveLimit(limit), above
	}
	out.rows = append(out.rows, argument{word: "auto", about: i18n.T("Use the default level")})
	if !m.opts.workflowsOff() {
		out.rows = append(out.rows, argument{word: ultracode, about: i18n.T("Dynamic workflows on every task, this session only")})
	}
	return out
}
