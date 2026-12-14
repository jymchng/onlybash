//go:build !windows

package tui

import "os"

// openTerminalInput opens the terminal for input when stdin is not one
// (bubbletea does the same itself; doing it here lets the escape-sequence
// reader wrap the terminal too).
func openTerminalInput() *os.File {
	f, err := os.Open("/dev/tty")
	if err != nil {
		return nil
	}
	return f
}
