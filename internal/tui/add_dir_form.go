package tui

// The form that asks for a folder: /add-dir without one, and "Add directory…"
// in /permissions. It lists the folders that go on from what is typed.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// askForDir opens the form alone, for /add-dir.
func (m *model) askForDir() {
	m.permPanel = &permSheet{tab: permTabWorkspace, form: &permForm{dir: true}, alone: true}
	m.menuOpen, m.mentionOpen = false, false
}

// dirFormRows are the folders below the input. There are none before something
// is typed.
func (m *model) dirFormRows(f *permForm) []mention {
	if f.input == "" {
		return nil
	}
	return m.cdTargets(f.input)
}

func (m *model) dirFormKey(msg tea.KeyMsg) tea.Cmd {
	s := m.permPanel
	f, rows := s.form, m.dirFormRows(s.form)
	typed := func(text string) { f.input, f.choice, f.err = text, 0, "" }
	switch key := msg.String(); key {
	case "ctrl+c", "esc":
		if key == "ctrl+c" && !s.alone {
			return nil
		}
		s.form = nil
		if s.alone {
			m.permPanel = nil
			m.sessionReply("/add-dir", i18n.T("Did not add a working directory."), false)
		}
	case "up":
		f.choice = max(0, f.choice-1)
	case "down":
		f.choice = max(0, min(len(rows)-1, f.choice+1))
	case "tab":
		if f.choice < len(rows) {
			typed(rows[f.choice].Token)
		}
	case "enter":
		return m.dirFormAdd()
	case "ctrl+u":
		typed("")
	case "backspace":
		if r := []rune(f.input); len(r) > 0 {
			typed(string(r[:len(r)-1]))
		}
	default:
		if msg.Type == tea.KeyRunes {
			typed(f.input + typedLine(msg.Runes))
		} else if msg.Type == tea.KeySpace {
			typed(f.input + " ")
		}
	}
	return nil
}

// dirFormAdd adds what is typed, not the marked row: that is for tab.
func (m *model) dirFormAdd() tea.Cmd {
	s := m.permPanel
	in := strings.TrimSpace(s.form.input)
	if in == "" {
		s.form.err = i18n.T("Give a directory path.")
		return nil
	}
	had := m.workingDirs()
	abs, added, err := m.addDir(in)
	switch {
	case err != nil:
		s.form.err = err.Error()
	case !added:
		s.form.err = i18n.F("%s is already a working directory.", abs)
	case s.alone:
		m.permPanel = nil
		return m.dirAdded("/add-dir", abs, had) // permissionsKey loads its skills
	default:
		s.changes = append(s.changes, i18n.F("Added %s as a working directory for this session", abs))
		s.form = nil
	}
	return nil
}

func (m *model) renderDirForm(f *permForm, width int, line func(string)) {
	st := m.styles
	text := max(10, width-4)
	line(st.bold.Render(i18n.T("Add directory to workspace")))
	for _, l := range wrapText(i18n.T("OnlyBash will be able to read files in this directory and make edits when auto-accept edits is on."), text) {
		line(st.dim.Render(l))
	}
	line(i18n.T("Directory path"))
	if f.input == "" {
		line("> " + st.dim.Render("../other-project"))
	} else {
		for i, l := range folderRows(termtext.Printable(f.input), width-6) {
			line(map[bool]string{true: "> ", false: "  "}[i == 0] + l)
		}
	}
	if f.err != "" {
		for _, l := range strings.Split(ansi.Wrap(f.err, text, "/"), "\n") {
			line(st.red.Render(l))
		}
	}
	rows := m.dirFormRows(f)
	for i, r := range rows {
		// The end of the path: all of them begin with what is typed. No row takes
		// a click, which would press enter and add what is typed.
		name := r.Token[strings.LastIndexByte(strings.TrimSuffix(r.Token, "/"), '/')+1:]
		name = ansi.Truncate(name, max(10, width-6), "…")
		if i == f.choice {
			line(st.accent.Render("❯ " + name))
		} else {
			line("  " + name)
		}
	}
	hint := i18n.T("enter to add · esc to cancel")
	if len(rows) > 0 {
		hint = i18n.T("↑/↓ to navigate · tab to complete · enter to add · esc to cancel")
	}
	for _, l := range wrapText(hint, text) {
		line(st.dim.Render(l))
	}
}
