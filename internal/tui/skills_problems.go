package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// skillProblems are the lines of /skills about what is wrong with skills. Each
// names its file whole. Those for which room, in lines, is too little are
// counted: the keys below them must stay on the screen.
func skillProblems(problems []string, width, room int) (lines []string) {
	for i, p := range problems {
		next := strings.Split(ansi.Wrap("⚠ "+termtext.Printable(p), max(10, width-4), "/"), "\n")
		last := i == len(problems)-1
		if i > 0 && (len(lines)+len(next) > room || !last && len(lines)+len(next) == room) {
			return append(lines, i18n.F("and %d more: onlybash skills", len(problems)-i))
		}
		lines = append(lines, next...)
	}
	return lines
}
