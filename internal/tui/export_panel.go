package tui

// /export [--all] [file], after Claude Code's documentation: with a name the
// stored conversation is written to that file, unless it is there already;
// without one a sheet offers the clipboard or a file, and asks before it
// replaces one.

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/export"
	"github.com/jymchng/onlybash/internal/i18n"
)

// clipboardMax is the longest conversation sent to the clipboard.
const clipboardMax = 4_000_000

type exportView struct {
	_       [0]func()
	command string // as typed
	all     bool
	file    bool // the file row is chosen, else the clipboard
	naming  bool
	replace bool // asking whether to replace path
	name    string
	path    string
	problem string
}

// exportDoneMsg is the end of an export.
type exportDoneMsg struct {
	command, text string
	failed        bool
}

func (m *model) exportCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/export " + args)
	name := strings.TrimSpace(args)
	all := false
	if rest, ok := strings.CutPrefix(name, "--all"); ok && (rest == "" || rest[0] == ' ') {
		name, all = strings.TrimSpace(rest), true
	}
	if m.sessionID == "" || m.opts.Client == nil {
		m.sessionReply(command, i18n.T("Nothing to export yet. Send a message first."), true)
		return nil
	}
	if name == "" {
		m.info = &infoSheet{tabs: []string{i18n.Mark("Export")}, export: &exportView{
			command: command, all: all, name: "conversation-" + time.Now().Format("2006-01-02-150405") + ".txt",
		}}
		m.menuOpen, m.mentionOpen = false, false
		return nil
	}
	path, err := exportPath(name)
	if err != nil {
		m.sessionReply(command, i18n.T("Export failed: ")+m.errText(err, "/export <file>"), true)
		return nil
	}
	return m.exportTo(command, path, all, false)
}

// exportPath is the file a typed or dragged-in name means.
func exportPath(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := len(name); n >= 2 && (name[0] == '"' || name[0] == '\'') && name[n-1] == name[0] {
		name = name[1 : n-1]
	}
	if name == "" {
		return "", errors.New(i18n.T("the file needs a name"))
	}
	if rest, ok := strings.CutPrefix(name, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		name = home + rest
	}
	if fi, err := os.Stat(name); err == nil && fi.IsDir() {
		return "", errors.New(i18n.F("%s is a folder; add a file name", name))
	}
	if filepath.Ext(name) == "" {
		name += ".txt"
	}
	return filepath.Abs(name)
}

func (m *model) exportOptions(all bool) export.Options {
	return export.Options{Title: m.opts.SessionTitle, Session: m.sessionID, Time: time.Now(), All: all}
}

// unfinished says what an export during a turn may lack.
func (m *model) unfinished() string {
	if m.running {
		return i18n.T(" The running turn is not complete in it.")
	}
	return ""
}

func (m *model) exportTo(command, path string, all, replace bool) tea.Cmd {
	c, o, note := m.opts.Client, m.exportOptions(all), m.unfinished()
	o.Markdown = export.IsMarkdown(path)
	say := m.errTextLater()
	return func() tea.Msg {
		size, err := export.Save(path, replace, func(w io.Writer) error {
			return export.Conversation(context.Background(), c, w, o)
		})
		switch {
		case errors.Is(err, export.ErrExists):
			return exportDoneMsg{command, i18n.F("%s is already there and was not changed. Type /export to choose another name or replace it.", path), true}
		case err != nil:
			return exportDoneMsg{command, i18n.T("Export failed: ") + say(err, "/export <file>"), true}
		}
		return exportDoneMsg{command, i18n.F("Conversation exported to %s (%s).%s", path, export.Size(size), note), false}
	}
}

type limitedText struct{ textBuilder }

func (b *limitedText) Write(p []byte) (int, error) {
	if b.Len()+len(p) > clipboardMax {
		return 0, errors.New(i18n.F("it is longer than %s, too long for the clipboard; export it to a file", export.Size(clipboardMax)))
	}
	return b.Builder.Write(p)
}

func (m *model) exportToClipboard(command string, all bool) tea.Cmd {
	c, o, note := m.opts.Client, m.exportOptions(all), m.unfinished()
	say := m.errTextLater()
	return func() tea.Msg {
		var b limitedText
		if err := export.Conversation(context.Background(), c, &b, o); err != nil {
			return exportDoneMsg{command, i18n.T("Export failed: ") + say(err, "/export <file>"), true}
		}
		if via := copyToClipboard(b.String()); via != "" {
			return exportDoneMsg{command, i18n.F("Conversation copied to the clipboard%s, %s.%s", via, export.Size(int64(b.Len())), note), false}
		}
		// Only the terminal can have taken it, and it does not answer.
		return exportDoneMsg{command, i18n.F("Conversation sent to your terminal's clipboard, %s. Not every terminal accepts it: if pasting gives nothing, export to a file.%s", export.Size(int64(b.Len())), note), false}
	}
}

func (m *model) handleExportKey(msg tea.KeyMsg) tea.Cmd {
	v, key := m.info.export, msg.String()
	if key == "ctrl+c" {
		m.info = nil
		return nil
	}
	switch {
	case v.replace:
		switch key {
		case "y":
			m.info = nil
			return m.exportTo(v.command, v.path, v.all, true)
		case "n", "esc":
			v.replace = false
		}
	case v.naming:
		switch {
		case key == "esc":
			v.naming, v.problem = false, ""
		case key == "enter":
			return m.exportNamed()
		case key == "backspace":
			if r := []rune(v.name); len(r) > 0 {
				v.name = string(r[:len(r)-1])
			}
			v.problem = ""
		case key == "ctrl+u":
			v.name, v.problem = "", ""
		case msg.Type == tea.KeyRunes, msg.Type == tea.KeySpace:
			text := string(msg.Runes)
			if text == "" {
				text = " "
			}
			v.name, v.problem = v.name+cleanLine(text), ""
		}
	default:
		switch key {
		case "esc":
			m.info = nil
		case "up":
			v.file = false
		case "down":
			v.file = true
		case "a":
			v.all = !v.all
		case "1", "2", "enter":
			if key != "enter" {
				v.file = key == "2"
			}
			if v.file {
				v.naming = true
				return nil
			}
			m.info = nil
			return m.exportToClipboard(v.command, v.all)
		}
	}
	return nil
}

// exportNamed takes the typed name; one that cannot be used is corrected in
// place.
func (m *model) exportNamed() tea.Cmd {
	v := m.info.export
	path, err := exportPath(v.name)
	if err != nil {
		v.problem = err.Error()
		return nil
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		v.problem = i18n.T("there is no folder ") + filepath.Dir(path)
		return nil
	}
	v.path = path
	if _, err := os.Stat(path); err == nil {
		v.replace = true
		return nil
	}
	m.info = nil
	return m.exportTo(v.command, path, v.all, false)
}

// cleanLine keeps typed or pasted text on one line.
func cleanLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, stripANSI(s))
}

func (m *model) exportTab(width int) []string {
	v, st := m.info.export, m.styles
	wrap := func(s string) []string { return wrapText(s, max(20, width-4)) }
	switch {
	case v.replace:
		return append(wrap(v.path), st.yellow.Render(i18n.T("This file is already there. Replace it?")))
	case v.naming:
		out := append([]string{i18n.T("File name:")}, wrap(v.name+"▏")...)
		if v.problem != "" {
			for _, l := range wrap(v.problem) {
				out = append(out, st.red.Render(l))
			}
		}
		return append(append(out, ""), wrap(i18n.T("Markdown when it ends in .md, else plain text."))...)
	}
	rows := []string{i18n.T("1. Copy to the clipboard"), i18n.T("2. Save to a file")}
	chosen := 0
	if v.file {
		chosen = 1
	}
	for i := range rows {
		if i == chosen {
			rows[i] = st.accent.Render("❯ " + rows[i])
		} else {
			rows[i] = "  " + rows[i]
		}
		rows[i] = st.hit(hitEnter, i, i == chosen) + rows[i]
	}
	long := i18n.T("Long tool results: shortened")
	if v.all {
		long = i18n.T("Long tool results: whole")
	}
	return append(rows, "", st.dim.Render("  "+long))
}

func (v *exportView) hint() string {
	switch {
	case v.replace:
		return i18n.T("y to replace · n to change the name")
	case v.naming:
		return i18n.T("enter to save · ctrl+u to clear · esc to go back")
	}
	return i18n.T("enter to choose · a for long results · esc to close")
}
