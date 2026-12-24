package tui

import (
	"encoding/json"
	"io"

	"github.com/jymchng/onlybash/internal/termtext"
)

// PrintNotStarted writes the JSON result of a run that could not start.
func PrintNotStarted(out io.Writer, why string) error {
	return json.NewEncoder(termtext.Terminal(out)).Encode(map[string]any{
		"type": "result", "subtype": "error_during_execution", "is_error": true, "result": why,
		"session_id": "", "num_turns": 0, "duration_ms": 0, "total_cost_usd": 0,
		"usage":       map[string]any{"input_tokens": 0, "output_tokens": 0},
		"stop_reason": nil, "terminal_reason": "error_during_execution",
	})
}
