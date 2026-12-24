package tui

import (
	"encoding/json"
	"io"

	"github.com/jymchng/onlybash/internal/termtext"
)

// PrintNotStarted writes the JSON result of a run that could not start.
func PrintNotStarted(out io.Writer, why string) error {
	return json.NewEncoder(termtext.Terminal(out)).Encode(resultLine("error_during_execution", why, "", nil))
}
