package runtime

// /compact as the prompt of a run: from -p, stream-json and --bg. The terminal
// app asks the server for it instead (internal/server CompactSession).

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/skills"
)

// invokedCompact is what follows /compact in a prompt that is this command.
func invokedCompact(cfg *Config) (focus string, ok bool) {
	if name, isCommand := skills.CommandName(cfg.Prompt); !isCommand || name != "compact" {
		return "", false
	}
	if isSubagent(cfg) || envvar.Truthy("DISABLE_COMPACT") || cfg.Task != nil && cfg.Task.Metadata["disable_skills"] == "true" {
		return "", false
	}
	if _, _, own := skills.Invoked(cfg.Skills, cfg.Prompt); own {
		return "", false // a skill of that name replaces it, as in the terminal
	}
	_, args := skills.CutCommand(cfg.Prompt)
	return strings.TrimSpace(args), true
}

// typedCompact completes a run that only summarises the conversation. The
// command itself is no part of the conversation. That there is nothing to
// summarise is an answer and no failure, as in Claude Code.
func (e *EngineImpl) typedCompact(ctx context.Context, st *runState, focus string) (*Result, error) {
	cfg := st.cfg
	st.contextTokens = EstimateTokens(st.tr.Size() + st.tr.ImageBytes())
	before := st.contextTokens
	err := e.compactRun(ctx, st, CompactManual, focus)
	if berr := e.interruption(ctx, st); berr != nil {
		return &Result{Elapsed: st.watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
	}
	text := ""
	switch {
	case err == nil:
		text = fmt.Sprintf("Compacted the conversation: about %d tokens are now %d.", before, st.contextTokens)
	case errors.Is(err, ErrNothingToCompact):
		text = "Not enough messages to compact."
	case errors.Is(err, ErrNotSmaller):
		text = "Not compacted: " + strings.TrimPrefix(err.Error(), "compact: ") + "."
	default:
		e.failRun(st, err, "failed")
		return &Result{Elapsed: st.watch()}, err
	}
	e.emitDeltas(cfg, text, 0)
	_ = e.checkpoint(context.WithoutCancel(st.callerCtx), st, "completed")
	e.transitionTask(cfg, core.TaskCompleted, text, "")
	e.emit(cfg, "task.completed", completionPayload(st, text))
	return &Result{Output: text, Usage: st.meter.Usage(), Cost: st.meter.Cost(), Elapsed: st.watch()}, nil
}
