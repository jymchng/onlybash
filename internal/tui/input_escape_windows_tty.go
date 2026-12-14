//go:build windows

package tui

import "os"

// openTerminalInput opens the Windows console for input when stdin is not one.
func openTerminalInput() *os.File {
	f, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	return f
}
