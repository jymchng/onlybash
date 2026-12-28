package tui

import (
	"strings"
	"testing"
	"unicode"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #464: as in Claude Code, a notification names the conversation and
// begins the answer or the question, unless showNotificationPreviews is off.
func TestNoticePreview(t *testing.T) {
	off := false
	m := newModel(Options{Plain: true, SessionTitle: "Fix the login"})
	m.notify.reply = noticeLine("\n```\n## **All** tests pass.\nMore of it.")
	m.question = &questionSheet{questions: []core.Question{{Question: "Which one?"}}}
	for _, c := range []struct {
		name, title string
		kind        notice
		previews    *bool
		want        string
	}{
		{"done", "Fix the login", noticeDone, nil, " · Fix the login: All** tests pass."},
		{"asks", "Fix the login", noticeAsk, nil, " · Fix the login: Which one?"},
		{"failed", "Fix the login", noticeFailed, nil, " · Fix the login"},
		{"no name yet", "", noticeAsk, nil, ": Which one?"},
		{"turned off", "Fix the login", noticeDone, &off, ""},
	} {
		m.opts.SessionTitle = c.title
		m.opts.Screen = &config.Settings{ShowNotificationPreviews: c.previews}
		if got := m.noticePreview(c.kind); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// The model's words cannot end the sequence, start another or fill the screen.
	for _, r := range noticeLine("a\x1b]52;c;ZXZpbA==\a\u009cb\u202e" + strings.Repeat("x", 500)) {
		if !unicode.IsPrint(r) {
			t.Errorf("%U is kept", r)
		}
	}
	if n := len([]rune(noticeLine(strings.Repeat("x", 500)))); n > 121 {
		t.Errorf("%d characters", n)
	}
}
