package tui

// The title of the terminal's window or tab: the conversation's title, with a
// sign for what it does.

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	tabWorking = "● "
	tabWaiting = "? " // for the person's answer
	tabDone    = "✓ "

	// The terminal keeps its title and takes it back (XTWINOPS); one that
	// cannot ignores both.
	keepTitle = "\x1b[22;0t"
	backTitle = "\x1b[23;0t"
)

// tabTitle is what the terminal shows. The model has none where the title is
// not OnlyBash's to change.
type tabTitle struct {
	shown  string
	worked bool // something ran in the conversation conv
	conv   int
	made   string // the generated title of the conversation session
	of     string

	known    chan bool // the terminal's answer that it knows the protocol
	protocol bool      // the terminal shows the state itself (program_status.go)
	state    string    // what it was told
}

func newTabTitle() *tabTitle {
	if name, _ := envvar.First(envvar.DisableTerminalTitle, envvar.DisableTerminalTitleCC); envvar.Truthy(name) {
		return nil
	}
	return new(tabTitle)
}

// showTitle sets the terminal's title when it changed.
func (m *model) showTitle() tea.Cmd {
	t := m.tab
	if t == nil {
		return nil
	}
	if t.conv != m.conv {
		t.conv, t.worked = m.conv, false
	}
	name := m.opts.SessionTitle
	if m.titleAuto {
		t.made, t.of = name, m.sessionID
	} else if name != "" && turnedOff(m.opts.screen().TerminalTitleFromRename) {
		if name = ""; t.of == m.sessionID {
			name = t.made
		}
	}
	if e := m.openedSession(); e != nil {
		name = e.Title
	}
	sign := ""
	switch {
	case m.question != nil:
		t.worked, sign = true, tabWaiting
	case m.atWork():
		t.worked, sign = true, tabWorking
	case t.worked:
		sign = tabDone
	}
	if t.protocol {
		sign = ""
	}
	title := sign + firstNonEmptyStr(termtext.Printable(name), "onlybash")
	if title == t.shown {
		return nil
	}
	t.shown = title
	return tea.SetWindowTitle(title)
}

// askTitle has the daemon title the conversation that a prompt begins.
func (m *model) askTitle(prompt string, md map[string]string) {
	if m.tab != nil && typedPrompt(prompt) == prompt {
		md[core.MetaTitle] = "true"
	}
}

// titled takes over a generated title, unless the person gave a name.
func (m *model) titled(title string, auto bool) {
	if auto && title != "" && m.pendingTitle == "" && (m.opts.SessionTitle == "" || m.titleAuto) {
		m.opts.SessionTitle, m.titleAuto = title, true
	}
}
