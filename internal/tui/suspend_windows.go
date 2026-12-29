package tui

import (
	"errors"
	"os"
)

const canSuspend = false

var errNoShell = errors.New("this system cannot suspend a program")

func stopSelf() bool { return false }

// guard does nothing: a console on Windows gets its modes back from the shell.
type guard struct{}

func (guard) begin(*os.File) {}
func (guard) end()           {}
