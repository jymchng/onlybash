package tui

import (
	"strings"

	"github.com/jymchng/onlybash/internal/termtext"
)

// noticeLine is the first line of a text that says something, without the
// signs of Markdown at its start.
func noticeLine(text string) string {
	for line := range strings.Lines(text) {
		line = termtext.Printable(strings.TrimSpace(line))
		if strings.HasPrefix(line, "```") {
			continue
		}
		if line = strings.TrimLeft(line, "#>*-_|=`~ "); line != "" {
			return truncate(line, 120)
		}
	}
	return ""
}

// noticePreview is what a notification says of the conversation: its name,
// and how the answer or the question begins. An error's text is not in it.
func (m *model) noticePreview(kind notice) string {
	if turnedOff(m.opts.screen().ShowNotificationPreviews) {
		return ""
	}
	out, begins := "", ""
	switch kind {
	case noticeDone:
		begins = m.notify.reply
	case noticeAsk:
		if q := m.question; q != nil && len(q.questions) > 0 {
			begins = noticeLine(q.questions[0].Question)
		}
	}
	if name := noticeLine(m.opts.SessionTitle); name != "" {
		out = " · " + truncate(name, 40)
	}
	if begins != "" {
		out += ": " + begins
	}
	return out
}
