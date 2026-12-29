package hooks

import (
	"context"
	"errors"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// typeAgent has a subagent look into the matter before it says yes or no
// (card #515).
const typeAgent = "agent"

// judged reports whether a model gives the hook's verdict.
func (h Handler) judged() bool { return h.Type == typePrompt || h.Type == typeAgent }

// agentEvent reports whether Claude Code documents agent hooks for the event.
func agentEvent(event string) bool { return promptEvent(event) && event != PermissionRequest }

// investigate runs an agent hook.
func investigate(ctx context.Context, j job, stdin string, start func(context.Context, string, string) (string, error)) (*sandbox.ExecResult, error) {
	if start == nil {
		return nil, errors.New("no subagent can be started here")
	}
	return within(ctx, j, func(ctx context.Context) (string, error) { return start(ctx, j.h.Model, question(j.h.Prompt, stdin)) })
}

// ForHookAgent leaves the hooks that the subagent of an agent hook has: those
// about its tool calls, but no agent hook, which would start another.
func (set *Set) ForHookAgent() {
	for i := range set.Sources {
		for j := range set.Sources[i].Handlers {
			if h := &set.Sources[i].Handlers[j]; h.Type == typeAgent || !toolEvent(h.Event) {
				h.State, h.Problem = StateUnsupported, "it does not concern the subagent of a hook"
			}
		}
	}
}
