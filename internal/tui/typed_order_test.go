package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Whatever list is open, letters that are typed fast do not change places: a
// sheet that gave a key back as a message of a command had it come after
// those typed behind it (/diff became diff/ over /rewind).
func TestTypedLettersKeepTheirOrder(t *testing.T) {
	const typed = "/zwkjbfgmuhy-xlo"
	sheets := everySheet()
	sheets["rewindList"] = func(m *model) { m.openRewindList([]rewindPrompt{{}, {}}, "") }
	sheets["none"] = func(*model) {}
	delete(sheets, "login") // letters there are the site's business: login_test.go
	for name, open := range sheets {
		for _, burst := range []int{1, 4} {
			m := waitingModel()
			open(&m)
			var late []tea.Cmd
			for rest := []rune(typed); len(rest) > 0; {
				n := min(burst, len(rest))
				next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: rest[:n]})
				m, late, rest = next.(model), append(late, cmd), rest[n:]
			}
			for _, cmd := range late {
				if k := keyFrom(cmd); k != nil {
					t.Errorf("%s: the key %q comes again, after those behind it", name, k)
				}
			}
			at := 0
			for _, r := range m.composedInput() {
				for at < len(typed) && rune(typed[at]) != r {
					at++
				}
				if at++; at > len(typed) {
					t.Errorf("%s: %q was typed and the prompt has %q", name, typed, m.composedInput())
					break
				}
			}
			if name == "none" && m.composedInput() != typed {
				t.Errorf("the prompt has %q", m.composedInput())
			}
		}
	}
}

// keyFrom runs a command, and those in it, and returns a key that one of them
// gives as its message.
func keyFrom(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	got := make(chan tea.Msg, 1)
	go func() {
		defer func() {
			if recover() != nil { // it wanted a daemon
				got <- nil
			}
		}()
		got <- cmd()
	}()
	select {
	case msg := <-got:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			return msg
		case tea.BatchMsg:
			for _, c := range msg {
				if k := keyFrom(c); k != nil {
					return k
				}
			}
		}
	case <-time.After(50 * time.Millisecond): // a clock
	}
	return nil
}
