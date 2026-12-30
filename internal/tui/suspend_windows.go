package tui

import "os"

const canSuspend = false

func stopSelf() bool { return false }

// guard does nothing: a console on Windows gets its modes back from the shell.
type guard struct{}

func (guard) begin(*os.File) {}
func (guard) end()           {}
