package runtime

import (
	"context"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/mcp"
)

// run runs the hooks about a question of the server. What they are told
// besides is of two names; the second can be "".
func (a *serverAsker) run(ctx context.Context, event string, f *mcp.Form, name string, value any, name2 string, value2 any) hooks.Outcome {
	more := map[string]any{name: value, "mcp_server_name": a.server, "mode": "form"}
	if f.Link != nil {
		more["mode"] = "url"
	}
	if f.ID != "" {
		more["elicitation_id"] = f.ID
	}
	if name2 != "" {
		more[name2] = value2
	}
	req := a.e.hookRequest(a.cfg, event)
	req.Kind, req.More = a.server, more
	return a.e.runHooks(ctx, a.cfg, req)
}

// askHooked has the Elicitation hooks answer a server's question, else the
// person, whose answer the ElicitationResult hooks can change. Hooks answer
// where nobody else can, too.
func (a *serverAsker) askHooked(ctx context.Context, f *mcp.Form) (values map[string]any, ok bool) {
	if a.cfg == nil || a.cfg.Hooks == nil {
		return a.askPerson(ctx, f)
	}
	name, value := "requested_schema", any(f.Schema)
	if f.Link != nil {
		name, value = "url", f.Link.URL
	} else if len(f.Schema) == 0 {
		name = ""
	}
	out := a.run(ctx, hooks.Elicitation, f, "message", f.Message, name, value)
	if out.Decision == hooks.Block || out.Action != "" {
		f.Hooked = true
	} else {
		values, ok = a.askPerson(ctx, f)
		if a.away || a.show == nil || ctx.Err() != nil {
			return values, ok // nobody answered
		}
		action := "decline"
		if name = ""; ok {
			if action = "accept"; f.Link == nil {
				name = "content"
			}
		}
		out = a.run(ctx, hooks.ElicitationResult, f, "action", action, name, values)
	}
	did := "declined"
	switch {
	case out.Decision == hooks.Block:
	case out.Action == "":
		return values, ok
	case out.Action == "cancel":
		f.Cancel, did = true, "cancelled"
	default:
		a.said = ""
		if out.Content != nil {
			values = out.Content
		} else if values == nil {
			values = map[string]any{}
		}
		return values, true
	}
	a.said = "The server asked the user something, and a hook the user configured " + did + " it."
	return nil, false
}
