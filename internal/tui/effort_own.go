package tui

// The place at the slider of /effort where a level of one's own is typed.

import (
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
	llm "github.com/jymchng/onlybash/internal/model"
)

type effortOwn struct {
	_      [0]func()
	typing bool // the cursor is there
	text   string
	wrong  string // why Enter did not take it
}

func (v *effortSlider) typing() bool { return v != nil && v.own != nil && v.own.typing }

// handleOwnEffortKey takes a key while the level is typed. False: it means
// what it means at the slider.
func (m *model) handleOwnEffortKey(msg tea.KeyMsg) bool {
	o := m.info.effort.own
	switch key := msg.String(); {
	case key == "esc" || key == "ctrl+c" || key == "tab":
		return false
	case key == "left" || key == "home" || key == "backspace" && o.text == "":
		o.typing, o.wrong = false, ""
		return key != "home"
	case key == "backspace":
		_, n := utf8.DecodeLastRuneInString(o.text)
		o.text, o.wrong = o.text[:len(o.text)-n], ""
	case key == "ctrl+u":
		o.text, o.wrong = "", ""
	case msg.Type == tea.KeyRunes && !msg.Alt || msg.Type == tea.KeySpace:
		o.text, o.wrong = shorten(o.text+strings.Join(strings.Fields(string(msg.Runes)), "-")), ""
	case key == "enter" || key == "ctrl+s":
		level, meant := llm.ReadEffort(o.text)
		switch {
		case level != "":
			m.applyEffort(level, key == "ctrl+s")
		case meant != "":
			o.wrong = i18n.F("Did you mean %s? It has a place above: ←", meant)
		default:
			o.wrong = i18n.T("One word of letters, digits, . _ and -, at most 64")
		}
	}
	return true
}

func shorten(s string) string {
	if r := []rune(s); len(r) > 64 {
		return string(r[:64])
	}
	return s
}

func (m *model) drawOwn(o *effortOwn, left string, say func(at, text string)) {
	st := m.styles
	if !o.typing {
		about := i18n.T("Custom…")
		if o.text != "" {
			about += " " + o.text
		}
		say(left, st.dim.Render(about+"  "+i18n.T("c to type a level of your provider's")))
		return
	}
	line := st.bold.Render(i18n.T("Custom:")) + " " + shownText(o.text) + "█"
	if o.text == "" {
		line += st.dim.Render(" " + i18n.T("one word, such as minimal"))
	}
	if say(left, line); o.wrong != "" {
		say(left, st.yellow.Render(o.wrong))
	}
}
