package runtime

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jymchng/onlybash/internal/model"
)

// TurnTool is a tool offered for one run only, implemented by the caller
// (the server's workflow driver, PRD-018). Built-in tools keep their names:
// a turn tool with a built-in's name is not offered. Deny rules and --tools
// never remove a turn tool, since the driver offered it on purpose and a
// phase without its transition tool could not finish. A turn tool call does
// not pass the permission gate: it changes only state the driver owns, as
// todo_write does.
type TurnTool struct {
	Schema model.ToolSchema
	// Call runs the tool; data becomes the result object for the model.
	Call func(ctx context.Context, args json.RawMessage) (data map[string]any, isError bool)
	// EndsTurn: when Call succeeds the run completes after this tool round,
	// as finish does; later calls in the round are not run, and each gets a
	// result saying so. The run's output is data["message"].
	EndsTurn bool
	// EndsTurnIf decides per call instead of EndsTurn, from the result data.
	EndsTurnIf func(data map[string]any) bool
	// Pinned tools are listed first, as finish and structured_output are.
	Pinned bool
}

// ends reports whether a successful call with result data ends the turn.
func (t *TurnTool) ends(data map[string]any) bool {
	if t.EndsTurnIf != nil {
		return t.EndsTurnIf(data)
	}
	return t.EndsTurn
}

// turnTool is cfg's turn tool called name, if any.
func turnTool(cfg *Config, name string) *TurnTool {
	for i := range cfg.TurnTools {
		if cfg.TurnTools[i].Schema.Name == name {
			return &cfg.TurnTools[i]
		}
	}
	return nil
}

// registerTurnTools adds cfg's turn tools after every filter, pinned ones
// first in the order given.
func registerTurnTools(r *toolRegistry, cfg *Config, builtin map[string]bool) {
	var pinned []string
	for i := range cfg.TurnTools {
		tt := cfg.TurnTools[i]
		name := tt.Schema.Name
		if name == "" || builtin[name] || r.has(name) {
			continue
		}
		r.register(tool{schema: tt.Schema, exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			if tt.Call == nil {
				return errorResult("%s is not available", name)
			}
			data, isErr := tt.Call(ctx, raw)
			if data == nil {
				data = map[string]any{}
			}
			return toolResult{Data: data, IsError: isErr}
		}})
		if tt.Pinned {
			pinned = append(pinned, name)
		}
	}
	for i := len(pinned) - 1; i >= 0; i-- {
		r.pin(pinned[i])
	}
}

// notRunResult is the result of a call after a turn-ending tool in the
// same round.
func notRunResult(endedBy string) string {
	return toolResult{Data: map[string]any{
		"error": fmt.Sprintf("not run: %s ended the turn before this call", endedBy),
	}, IsError: true}.encode()
}
