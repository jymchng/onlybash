package tui

import (
	"reflect"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// wakes runs cmd, and what it is made of, and counts the calls to draw again.
func wakes(cmd tea.Cmd) (n int) {
	if cmd == nil {
		return 0
	}
	switch msg := cmd().(type) {
	case exitDisarmMsg:
		return 1
	case tea.BatchMsg:
		for _, c := range msg {
			n += wakes(c)
		}
	}
	return n
}

// A notice above the prompt goes when its time is over, with nobody typing:
// the program is woken once for each, and not for one that stays as it is.
func TestNoticeEnds(t *testing.T) {
	says := func(text string) tea.Msg {
		return bgMsg(func(m *model) tea.Cmd {
			m.toast, m.toastUntil = text, time.Now().Add(50*time.Millisecond)
			return nil
		})
	}
	nothing := bgMsg(func(*model) tea.Cmd { return nil })
	m := newModel(plainOpts())
	m.toast, m.toastUntil = "", time.Time{}
	step := func(msg tea.Msg, want int) {
		t.Helper()
		next, cmd := m.Update(msg)
		m = next.(model)
		if n := wakes(cmd); n != want {
			t.Errorf("woken %d times, want %d", n, want)
		}
	}
	step(nothing, 0)
	for _, text := range []string{"Focus view off", "another one", "auto · /effort"} {
		step(says(text), 1)
		if m.toast != text || m.notice() != "" {
			t.Errorf("%q: %q, shown %q", text, m.toast, m.notice())
		}
		step(exitDisarmMsg{}, 0)
	}
	// One that is still shown is not waited for again.
	m.toast, m.toastUntil = "on the screen", time.Now().Add(time.Minute)
	step(nothing, 0)
}

// The notice of the level at the start, before any key.
func TestNoticeEndsAtTheStart(t *testing.T) {
	m := lookModel(t, "")
	if m.noticeEnds() != nil {
		t.Error("woken for no notice")
	}
	m.sayEffortAtStart()
	m.toastUntil = time.Now().Add(20 * time.Millisecond)
	if wake := m.noticeEnds(); wake == nil || !reflect.DeepEqual(wake(), exitDisarmMsg{}) || m.notice() != "" {
		t.Errorf("%q would stay", m.notice())
	}
}
