// Package quietterm keeps a program that only starts from asking the terminal
// anything. Bubble Tea asks for the background colour in its init, so every
// command did, `onlybash version` too, and a terminal that never answers held
// it up for five seconds. termenv does not ask a terminal named dumb, so that is
// its name until Bubble Tea's init has run; package restore gives the right one
// back. The TUI asks by itself, once, when its theme needs to know.
//
// Go initialises packages in the order of their import paths as soon as what
// they import is ready. This one imports nothing that termenv does not, and its
// path comes before termenv's, which Bubble Tea imports: so it is always first.
// TestStartAsksTheTerminalNothing says when that no longer holds.
package quietterm

import "os"

var term, set = os.LookupEnv("TERM")

func init() { _ = os.Setenv("TERM", "dumb") }

// Restore gives TERM back.
func Restore() {
	if set {
		_ = os.Setenv("TERM", term)
	} else {
		_ = os.Unsetenv("TERM")
	}
}
