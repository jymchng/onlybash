package tui

import (
	"context"
	"io"
)

// PrintNotStarted writes the JSON result of a run that could not start.
func PrintNotStarted(out io.Writer, why string) error {
	return (&Options{Out: out}).lineOut().write(context.Background(), failedLine("error_during_execution", why, ""))
}
