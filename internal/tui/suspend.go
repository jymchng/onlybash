package tui

import (
	"io"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// suspendCommand is Ctrl+Z: the shell gets its terminal back until "fg", as
// with Claude Code. What the agent does goes on: the daemon does it.
type suspendCommand struct{ note string }

func (*suspendCommand) SetStdin(io.Reader)  {}
func (*suspendCommand) SetStdout(io.Writer) {}
func (*suspendCommand) SetStderr(io.Writer) {}

func (s *suspendCommand) Run() error {
	_, _ = io.WriteString(os.Stdout, s.note)
	if !stopSelf() {
		return errNoShell
	}
	return nil
}

type backMsg struct{ err error }

func (m *model) suspend() tea.Cmd {
	note := "\r\nOnlyBash is suspended. `fg` brings it back.\r\n"
	if m.progressOn {
		note = progressOff + note
	}
	return tea.Exec(&suspendCommand{note}, func(err error) tea.Msg { return backMsg{err} })
}

func (m *model) isBack(msg backMsg) {
	m.progressOn = false // the terminal is told again
	if msg.err != nil {
		m.toast, m.toastUntil = "ctrl+z: "+msg.err.Error(), time.Now().Add(3*time.Second)
	}
}
