package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// folderRows is a folder on as many lines as it needs. Nothing of it is cut:
// its end is what tells two folders apart.
func folderRows(dir string, width int) []string {
	return strings.Split(ansi.Hardwrap(dir, max(10, width), true), "\n")
}
