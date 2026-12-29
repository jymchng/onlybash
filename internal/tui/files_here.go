package tui

import (
	"os"
	"slices"

	"github.com/jymchng/onlybash/internal/i18n"
)

// sayFilesHere tells the person that a file dropped on the terminal stays on
// this computer: a conversation on another one looks for the path there. The
// prompt goes out all the same, for the two may share a folder.
func (m *model) sayFilesHere(text string) {
	place := m.signInPlace()
	if place == "" {
		return
	}
	paths, _ := findPaths(text)
	for _, p := range paths {
		if !slices.Contains(m.dropped, p.path) {
			continue
		}
		if _, err := os.Stat(p.path); err == nil {
			m.history = append(m.history, m.noticeLine(i18n.F("%s was not sent: it is on this computer, and the agent looks for this path on %s. Copy it there first.", shownText(p.path), place)))
		}
	}
}
