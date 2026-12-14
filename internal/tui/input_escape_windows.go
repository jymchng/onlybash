//go:build windows

package tui

import (
	"time"

	"github.com/charmbracelet/x/term"
)

// isTerminalFd reports whether fd is a terminal.
func isTerminalFd(fd uintptr) bool { return term.IsTerminal(fd) }

// waitReadable reports whether input is ready on fd. Windows has no unix-style
// poll here, so it never waits: delivering a partial sequence is better than
// blocking the read loop on a Read that would only return when the user types
// again (which would hang the Esc key). Console input on Windows arrives as
// whole events, so split sequences are not expected there.
func waitReadable(_ uintptr, _ time.Duration) bool { return false }
