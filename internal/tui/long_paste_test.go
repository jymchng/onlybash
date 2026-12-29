package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A paste comes whole, whatever its size and wherever the reads end.
func TestLongPastes(t *testing.T) {
	for _, size := range []int{0, 1, 300, longPasteBytes, 5 << 20} {
		for _, step := range []int{7, 256} {
			if size > 1<<20 && step < 256 {
				continue
			}
			t.Run(fmt.Sprint(size, " by ", step), func(t *testing.T) {
				text := strings.Repeat("wörter und \x1b[A mehr\n", size/21+1)[:size]
				in := "a" + pasteBegins + text + pasteEnds + "b" + pasteBegins + "short" + pasteEnds + "c"
				l := new(longPastes)
				var out []byte
				passed := 0
				for len(in) > 0 {
					n := min(step, len(in))
					got := l.keep([]byte(in[:n]))
					out, in, passed = append(out, got...), in[n:], passed+len(got)
				}
				if l.reading != nil {
					t.Fatal("still reading")
				}
				long := size+len(pasteBegins) >= longPasteBytes
				if want := size + 100; !long && passed > want || long && passed > 200 {
					t.Errorf("%d bytes went to Bubble Tea", passed)
				}
				var pasted []string
				rest := string(out)
				for {
					before, after, ok := strings.Cut(rest, pasteBegins)
					if !ok {
						pasted = append(pasted, before)
						break
					}
					body, next, _ := strings.Cut(after, pasteEnds)
					key := l.whole(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(body)}).(tea.KeyMsg)
					pasted, rest = append(pasted, before, string(key.Runes)), next
				}
				want := []string{"a", strings.ToValidUTF8(text, ""), "b", "short", "c"}
				if strings.Join(pasted, "|") != strings.Join(want, "|") {
					t.Errorf("%d parts came, not what was pasted", len(pasted))
				}
				if len(l.texts) != 0 {
					t.Error("a text is still kept")
				}
			})
		}
	}
	// Text that looks like a name is text.
	name := tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(longPasteName + "1")}
	if got := new(longPastes).whole(name).(tea.KeyMsg); string(got.Runes) != longPasteName+"1" {
		t.Errorf("%q", string(got.Runes))
	}
}

// A person who pastes 5 MB twice does not wait for it.
func TestLongPasteInThePrompt(t *testing.T) {
	m := historyModel(plainOpts(), 5)
	key := tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(strings.Repeat("a line that is pasted, with some words in it\n", 5<<20/45))}
	for range 2 {
		next, _ := m.Update(key)
		m = next.(model)
		if view := m.View(); !strings.Contains(view, "Pasted text #") {
			t.Fatalf("no token:\n%.3000s", view)
		} else if strings.Contains(view, "paste again") {
			t.Error("it offers to show 5 MB in the prompt")
		}
	}
}
