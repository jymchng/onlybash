package main

import (
	"io"

	"github.com/jymchng/onlybash/internal/tui"
)

// failJSON is fail for a run with JSON output, whose last line says how it
// ended also when nothing began.
func failJSON(stdout, stderr io.Writer, err error) int {
	_ = tui.PrintNotStarted(stdout, err.Error())
	return fail(stderr, err)
}
