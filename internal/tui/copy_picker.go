package tui

// /copy's picker: an answer with code or quotes offers each of them, or all
// of it. After Claude Code's documentation of /copy and copyFullResponse.

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// copyItem is a part of an answer that can be copied by itself.
type copyItem struct {
	name, text string
	code       bool
}

// copyView is the open picker.
type copyView struct {
	_     [0]func()
	items []copyItem // the whole answer first
	sel   int        // len(items): always all of it
}

// copyParts are the code blocks and quotes of an answer, without their marks.
func copyParts(answer string) (out []copyItem) {
	lines := strings.Split(answer, "\n")
	for i := 0; i < len(lines); i++ {
		bare := strings.TrimLeft(lines[i], " \t")
		indent := lines[i][:len(lines[i])-len(bare)]
		if strings.HasPrefix(bare, ">") {
			var quote []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimLeft(lines[i], " \t"), ">"); i++ {
				quote = append(quote, strings.TrimPrefix(strings.TrimLeft(lines[i], " \t")[1:], " "))
			}
			i--
			out = append(out, copyItem{name: "Quote", text: strings.Join(quote, "\n")})
			continue
		}
		fence := bare[:len(bare)-len(strings.TrimLeft(bare, "`"))]
		if fence == "" {
			fence = bare[:len(bare)-len(strings.TrimLeft(bare, "~"))]
		}
		if len(fence) < 3 || strings.Contains(bare[len(fence):], "`") {
			continue
		}
		var code []string
		for i++; i < len(lines); i++ {
			if end := strings.TrimSpace(lines[i]); strings.HasPrefix(end, fence) && strings.Trim(end, fence[:1]) == "" {
				break
			}
			code = append(code, strings.TrimPrefix(lines[i], indent))
		}
		name := "Code"
		if lang, _, _ := strings.Cut(strings.TrimSpace(bare[len(fence):]), " "); lang != "" {
			name += " " + lang
		}
		out = append(out, copyItem{name: name, text: strings.Join(code, "\n"), code: true})
	}
	return out
}

// openCopy opens the picker, unless the answer is all there is to choose.
func (m *model) openCopy(answer string) bool {
	parts := copyParts(answer)
	if len(parts) == 0 {
		return false
	}
	if s, err := config.LoadSettings(); err == nil && s.CopyFullResponse != nil && *s.CopyFullResponse {
		return false
	}
	m.info = &infoSheet{tabs: []string{i18n.Mark("Copy")}, copy: &copyView{items: append([]copyItem{{name: i18n.T("Full response"), text: answer}}, parts...)}}
	m.menuOpen, m.mentionOpen = false, false
	return true
}

func (m *model) handleCopyKey(msg tea.KeyMsg) {
	v := m.info.copy
	key := msg.String()
	switch key {
	case "esc", "ctrl+c", "q":
		m.info = nil
	case "up", "k":
		v.sel = max(0, v.sel-1)
	case "down", "j":
		v.sel = min(len(v.items), v.sel+1)
	case "home":
		v.sel = 0
	case "end":
		v.sel = len(v.items)
	case "enter", "w":
		m.info = nil
		it := v.items[v.sel%len(v.items)]
		if v.sel == len(v.items) {
			if err := config.SetSetting("copyFullResponse", "true"); err != nil {
				m.sessionReply("/copy", i18n.T("Not saved. ")+m.errText(err, "/copy"), true)
			}
		}
		if key == "w" {
			path, err := writeCopy(&it)
			if err != nil {
				m.sessionReply("/copy", i18n.T("Not written. ")+m.errText(err, "/copy"), true)
				return
			}
			m.sessionReply("/copy", i18n.F("Wrote %d characters to %s", len([]rune(it.text)), path), false)
			return
		}
		m.copyText("/copy", it.text)
	}
}

// writeCopy writes a part to a new file that only the person can read.
func writeCopy(it *copyItem) (string, error) {
	name := "onlybash-copy-*.md"
	if it.code {
		name = "onlybash-copy-*.txt"
	}
	f, err := os.CreateTemp("", name)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(it.text + "\n")
	if e := f.Close(); err == nil {
		err = e
	}
	return f.Name(), err
}

func (m *model) copyText(command, text string) {
	n := len([]rune(text))
	if via := copyToClipboard(text); via != "" {
		m.sessionReply(command, i18n.F("Copied %d characters to the clipboard%s.", n, via), false)
		return
	}
	m.sessionReply(command, i18n.F("Copied %d characters through the terminal. Some terminals do not allow that; /export writes a file.", n), false)
}

func (m *model) copyTab(width, room int) []string {
	v, st := m.info.copy, m.styles
	var out []string
	from, to := window(v.sel, len(v.items)+1, room)
	for i := from; i < to; i++ {
		name, about := i18n.T("Always copy the full response"), i18n.T("no more question; /config turns it back")
		if i < len(v.items) {
			it := &v.items[i]
			name = it.name
			about = i18n.N(strings.Count(it.text, "\n")+1, "%d line", "%d lines") + " · " + firstLine(strings.TrimSpace(it.text))
		}
		name = padCells(termtext.Printable(name), 13)
		mark := "  "
		if i == v.sel {
			mark, name = st.cyan.Render("❯")+" ", st.cyan.Render(name)
		}
		out = append(out, st.hit(hitEnter, i, i == v.sel)+ansi.Truncate(mark+name+"  "+st.dim.Render(termtext.Printable(about)), width, "…"))
	}
	return out
}
