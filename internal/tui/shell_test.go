package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func keyRunes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func TestShellModeEntersAndLeaves(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 80, 24
	mm, _ := m.Update(keyRunes("!"))
	m = mm.(model)
	if !m.shellMode || m.input.Value() != "" || m.input.Prompt != shellPrompt {
		t.Fatalf("! did not enter shell mode: mode=%v value=%q prompt=%q", m.shellMode, m.input.Value(), m.input.Prompt)
	}
	if v := m.View(); !strings.Contains(v, "! for shell mode") {
		t.Fatalf("footer hint missing:\n%s", v)
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m = mm.(model)
	if m.shellMode || m.input.Prompt != "❯ " {
		t.Fatalf("backspace on empty prompt did not leave shell mode")
	}
	// "!" inside text is just a character.
	m.input.SetValue("hi")
	mm, _ = m.Update(keyRunes("!"))
	m = mm.(model)
	if m.shellMode {
		t.Fatalf("! after text entered shell mode")
	}
}

func TestShellModeRunsCommand(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 80, 24
	m.enterShellMode()
	m.input.SetValue("echo hello && seq 1 3 && ls /definitely-not-here")
	mm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if cmd == nil || !m.shellRunning || m.shellMode {
		t.Fatalf("enter did not start the command (running=%v mode=%v)", m.shellRunning, m.shellMode)
	}
	done, ok := cmd().(shellDoneMsg)
	if !ok {
		t.Fatalf("want shellDoneMsg")
	}
	if done.exitCode == 0 {
		t.Fatalf("ls of a missing path should fail: %+v", done)
	}
	mm, _ = m.Update(done)
	m = mm.(model)
	out := strings.Join(m.history, "")
	want := "! echo hello && seq 1 3 && ls /definitely-not-here\n  ⎿  hello\n     1\n     2\n     3\n     ls: "
	if !strings.Contains(out, want) {
		t.Fatalf("missing %q in:\n%s", want, out)
	}
	if m.shellRunning {
		t.Fatalf("still running")
	}
}

func TestShellOutputBlock(t *testing.T) {
	t.Parallel()
	if got := RenderShellOutput(ptr(plainOpts()), shellDoneMsg{command: "true"}, 80); got != "  ⎿  (No output)\n\n" {
		t.Fatalf("empty: %q", got)
	}
	if got := RenderShellOutput(ptr(plainOpts()), shellDoneMsg{command: "false", exitCode: 1}, 80); !strings.Contains(got, "Error: Exit code 1") {
		t.Fatalf("failure: %q", got)
	}
	long := strings.Repeat("x\n", shellBlockLines+5)
	if got := RenderShellOutput(ptr(plainOpts()), shellDoneMsg{stdout: long}, 80); !strings.Contains(got, "… +5 lines") {
		t.Fatalf("tail: %q", got)
	}
	in := shellTurnInput(shellDoneMsg{command: "ls /x", stderr: "nope\n", exitCode: 2})
	for _, w := range []string{"<bash-input>ls /x</bash-input>", "<bash-stderr>nope</bash-stderr>", "<bash-exit-code>2</bash-exit-code>"} {
		if !strings.Contains(in, w) {
			t.Fatalf("missing %q in %q", w, in)
		}
	}
}
