package hooks

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/termtext"
)

// A Runner that is Alone works for another program (`onlybash mcp serve`):
// there is no conversation, no model and no MCP server, and nobody reads that
// a hook did not run. A tool call that such a hook is about is blocked.

// heldBack says which hook about a tool call cannot run, and why; "" when all
// can, or the person denied them or switched them off.
func (r *Runner) heldBack(tool string, input json.RawMessage) string {
	for i := range r.set.Sources {
		src := &r.set.Sources[i]
		concerns := func(h Handler) bool {
			return (h.Event == PreToolUse || h.Event == PostToolUse || h.Event == PostToolUseFailure) && r.about(h, tool, input)
		}
		switch src.Status {
		case StatusDenied, StatusDisabled:
			continue
		case StatusApproved:
		default:
			if len(src.Handlers) > 0 && !slices.ContainsFunc(src.Handlers, concerns) {
				continue
			}
			why := strings.ReplaceAll(string(src.Status), "_", " ")
			if src.Error != "" {
				why += " (" + termtext.Printable(src.Error) + ")"
			}
			return fmt.Sprintf("the hooks in %s are %s. The user can change that: %s", src.Label(), why, HowTo(*src))
		}
		for _, h := range src.Handlers {
			why := ""
			switch {
			case !concerns(h):
			case h.State != "":
				why = "is " + h.State + " (" + h.Problem + ")"
			case h.Type == typePrompt:
				why = "needs a model"
			case h.Type == typeAgent:
				why = "needs a subagent"
			case h.Type == typeMCP:
				why = "needs a connected MCP server"
			case !r.stillPinned(job{src: src, h: h}):
				why = "runs a script that changed since it was approved. The user can approve it again: " + ApproveCommand(*src)
			}
			if why != "" {
				return fmt.Sprintf("the %s hook %q in %s %s", h.Event, termtext.Printable(h.name()), src.Label(), termtext.Printable(why))
			}
		}
	}
	return ""
}

// about reports whether a tool event's hook is for this call.
func (r *Runner) about(h Handler, tool string, input json.RawMessage) bool {
	return h.matchesTool(tool) && (h.If == "" || h.State != "" || r.match == nil || r.match(h.If, tool, input))
}
