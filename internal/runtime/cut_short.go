package runtime

import (
	"context"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// answerCutShort looks at a reply that would end the turn. It returns the
// text to go on with, and an error when the provider ended the reply before
// its end: such an answer is not a result. A subagent's text goes to its
// parent all the same, with a word on it.
func answerCutShort(cfg *Config, st *runState, resp *model.Response) (string, error) {
	text := resp.Message.Content
	if len(resp.Message.ToolCalls) > 0 {
		return text, nil
	}
	if resp.StopReason == model.StopMaxTokens && taskSchema(cfg) != nil && st.misses+1 < structuredAttempts() {
		return text, nil // it is asked again for the result
	}
	some := strings.TrimSpace(text) != ""
	err := model.CutShort(resp.StopReason, some)
	if err != nil && some && isSubagent(cfg) && taskSchema(cfg) == nil {
		what, _, _ := strings.Cut(err.Error(), ". ")
		return text + "\n\n[" + what + ". What is above may be incomplete.]", nil
	}
	return text, err
}

// endCutShort ends the turn with that error. The text stays in the
// conversation, so that "continue" goes on from it.
func (e *EngineImpl) endCutShort(ctx context.Context, cfg *Config, st *runState, why error, text, replied string, at time.Time) error {
	if strings.TrimSpace(text) != "" {
		st.partial = text
		st.tr.Append(TranscriptEntry{Role: model.RoleAssistant, Content: text, Notice: cutNotice, Timestamp: at, Model: replied})
	}
	e.stopFailureHook(ctx, cfg, why, why.Error())
	if err := e.interruption(ctx, st); err != nil {
		return err
	}
	e.failRun(st, why, "failed")
	return why
}

const cutNotice = "This answer broke off and may be incomplete."
