package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func pasteText(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true}
}

const (
	hiddenText = "hid\u200bden\U000e0041 text"
	sentNotice = "Removed 2 invisible characters from your prompt"
	lookNotice = "Removed 2 invisible characters · review · enter to send"
)

// Enter removes what the screen did not show (card #282).
func TestInvisibleCharactersAreNotSent(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m = pressKeys(t, m, pasteText(hiddenText), kEnter)
	if h := strings.Join(m.history, ""); !m.running || !strings.Contains(h, "hidden text") || m.toast != sentNotice {
		t.Fatalf("running %v, toast %q, sent:\n%s", m.running, m.toast, h)
	}
	if got := m.inputHistory; len(got) != 1 || got[0] != "hidden text" {
		t.Fatalf("history keeps %q", got)
	}
	// Queued while the turn runs, from a collapsed paste.
	m = pressKeys(t, m, pasteText("1\n2\n3\n4 "+hiddenText), kEnter)
	if q := m.queuedTexts(); len(q) != 1 || q[0] != "1\n2\n3\n4 hidden text" {
		t.Fatalf("queued %q", q)
	}
	// Nothing to remove: no word about it.
	m.toast = ""
	if m = pressKeys(t, m, pasteText("می\u200cخواهم 👩\u200d💻"), kEnter); m.toast != "" || m.inputHistory[2] != "می\u200cخواهم 👩\u200d💻" {
		t.Fatalf("toast %q, history %q", m.toast, m.inputHistory)
	}
}

// A command or shell line waits to be looked at.
func TestCleanedCommandWaitsForASecondEnter(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"\u200b/no\U000e0041such thing", "\u200b!ec\U000e0041ho hi", "/nosuch a\u200brg\U000e0041", "1\u200b\n2\n3\n4\U000e0041"} {
		m := newModel(plainOpts())
		m.width, m.height = 60, 24
		shell := line[0] == '1'
		if shell {
			m = pressKeys(t, m, keyRunes("!"))
		}
		m = pressKeys(t, m, pasteText(line))
		m.menuOpen = false
		m = pressKeys(t, m, kEnter)
		want := strings.NewReplacer("\u200b", "", "\U000e0041", "").Replace(line)
		if got := m.expandPastes(m.composedInput()); got != want || m.running || m.shellRunning || len(m.inputHistory) != 0 {
			t.Fatalf("%q: draft %q, running %v/%v, history %q", line, got, m.running, m.shellRunning, m.inputHistory)
		}
		if v := m.View(); !strings.Contains(v, lookNotice) {
			t.Fatalf("%q: no notice at 60 columns:\n%s", line, v)
		}
		if m = pressKeys(t, m, kEnter); m.input.Value() != "" || len(m.inputHistory) != 1 || m.toast != "" {
			t.Fatalf("%q: the second Enter did not run it", line)
		}
		if m.shellCancel != nil {
			m.shellCancel()
		}
	}
}

func TestInitialPromptIsCleaned(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	o.InitialPrompt = hiddenText
	if m := newModel(o); m.opts.InitialPrompt != "hidden text" || !m.running || m.toast != sentNotice {
		t.Fatalf("prompt %q, running %v, toast %q", m.opts.InitialPrompt, m.running, m.toast)
	}
	o.InitialPrompt = "\u200b/clear\U000e0041"
	if m := newModel(o); m.opts.InitialPrompt != "" || m.running || m.input.Value() != "/clear" || m.toast != lookNotice {
		t.Fatalf("prompt %q, running %v, draft %q, toast %q", m.opts.InitialPrompt, m.running, m.input.Value(), m.toast)
	}
}

func TestHubTextIsCleaned(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.overlay = &overlayState{}
	if text, again := m.cleanHubText(hiddenText); text != "hidden text" || again || m.overlay.notice != sentNotice {
		t.Fatalf("%q, %v, %q", text, again, m.overlay.notice)
	}
	m.overlay.input = "\u200b/x\U000e0041"
	mm, _ := m.Update(kEnter)
	if o := mm.(model).overlay; o == nil || o.input != "/x" || o.notice != lookNotice {
		t.Fatalf("hub: %+v", o)
	}
}
