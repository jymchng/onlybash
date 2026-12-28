package tui

// ctrl+g edits the prompt in $VISUAL or $EDITOR (PRD-051): the input is
// written to a temporary .md file, the TUI steps aside while the editor
// runs, and the saved text replaces the input. An editor that fails, or a
// file left empty, keeps the input as it was.

import (
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/errs"
)

// externalEditorMsg carries the edited text back.
type externalEditorMsg struct {
	text string
	err  error
}

// editorCommand is $VISUAL, else $EDITOR, else vi (notepad on Windows),
// split into words so "code --wait" works.
func editorCommand() []string {
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if f := strings.Fields(os.Getenv(v)); len(f) > 0 {
			return f
		}
	}
	if runtime.GOOS == "windows" {
		return []string{"notepad"}
	}
	return []string{"vi"}
}

// onTerminal gives an editor the terminal itself. In screen reader mode the
// program's own output is not (mutedFile), and its input is not either where it
// is read through escapeReader: the editor would get a pipe, and nothing would
// go on after it until a key was pressed.
func onTerminal(c *exec.Cmd) *exec.Cmd {
	c.Stdin, c.Stdout = os.Stdin, os.Stdout
	return c
}

// openExternalEditor suspends the TUI and runs the editor on the input.
func (m *model) openExternalEditor() tea.Cmd {
	return editFile("onlybash-prompt-*.md", strings.Join(m.inputLines(), "\n"), func(path string, err error) tea.Msg {
		if err != nil {
			return externalEditorMsg{err: err}
		}
		data, err := os.ReadFile(path)
		return externalEditorMsg{text: strings.TrimRight(string(data), "\r\n"), err: err}
	})
}

// editFile runs the editor on a temporary file with text. done gets the file,
// which is removed after it.
func editFile(pattern, text string, done func(path string, err error) tea.Msg) tea.Cmd {
	editor := editorCommand()
	exe, err := exec.LookPath(editor[0])
	if err != nil {
		return func() tea.Msg { return done("", errs.Errorf("open editor: %w", err)) }
	}
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return func() tea.Msg { return done("", err) }
	}
	path := f.Name()
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr != nil || cerr != nil {
		_ = os.Remove(path)
		return func() tea.Msg { return done("", errs.Errorf("write %s: %v %v", path, werr, cerr)) }
	}
	return tea.ExecProcess(onTerminal(exec.Command(exe, append(editor[1:], path)...)), func(err error) tea.Msg {
		defer os.Remove(path)
		if err != nil {
			err = errs.Errorf("editor: %w", err)
		}
		return done(path, err)
	})
}

// applyExternalEdit puts the edited text in the input.
func (m *model) applyExternalEdit(msg externalEditorMsg) {
	if msg.err != nil {
		m.history = append(m.history, m.errorLine(msg.err.Error()))
		return
	}
	if strings.TrimSpace(msg.text) == "" {
		return
	}
	m.setComposed(msg.text)
	m.input.CursorEnd()
}
