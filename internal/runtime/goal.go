package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// GoalCheck is the verdict on a /goal condition, as Claude Code's Stop-hook
// check: has the conversation met it yet?
type GoalCheck struct {
	Met    bool   `json:"met"`
	Reason string `json:"reason"`
	// Limit: only a limit in the goal's own words ended it.
	Limit bool `json:"limit,omitempty"`
	// Impossible: nothing the agent can do would meet it.
	Impossible bool `json:"impossible,omitempty"`
	// unread: the reply had no verdict.
	unread bool
	// Tokens is what the check itself cost.
	Tokens int64 `json:"tokens"`
	// CostUSD is nil when the price is not known.
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// goalWindow is how much of the conversation's tail the check reads.
const goalWindow = 60 << 10

const goalPrompt = `You check whether a goal the user set has been met. Judge only from the conversation above: the agent's tool calls, their results and its messages. Be strict: claimed but unverified work does not count, and a goal that needs something to exist or pass is met only if the conversation shows it.

Goal: %s

A goal may name a limit of its own, such as "or stop after 20 turns". When only that limit is reached, reply with "met": true and "limit": true, and let the reason say what is still missing.

Some goals can never be met, whatever the agent does: they contradict themselves, or need something the conversation shows cannot be had here. Only when that is certain, reply with "met": false and "impossible": true, and let the reason say why. Slow progress, a failed attempt or the agent saying that it gives up is not enough.

Reply with a JSON object and nothing else: {"met": true|false, "limit": true|false, "impossible": true|false, "reason": "<one sentence: what shows it is met, or what is still missing>"}`

// CheckGoal asks the model whether the session's transcript shows the goal
// met. The transcript is read, never changed.
func CheckGoal(ctx context.Context, complete CompleteFunc, modelName string, tr *Transcript, goal string) (*GoalCheck, error) {
	if complete == nil {
		return nil, ErrNoModel
	}
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return nil, errs.Errorf("goal: the condition is empty")
	}
	conversation := renderForSummary(tr.Entries())
	if len(conversation) > goalWindow {
		conversation = "…\n" + conversation[len(conversation)-goalWindow:]
	}
	resp, err := complete(ctx, model.Request{
		Model:  modelName,
		System: "You are a strict reviewer. You answer only with the JSON object asked for.",
		Messages: []model.Message{{
			Role:    model.RoleUser,
			Content: "<conversation>\n" + conversation + "\n</conversation>\n\n" + fmt.Sprintf(goalPrompt, goal),
		}},
	})
	if err != nil {
		return nil, errs.Errorf("goal: %w", err)
	}
	out := parseGoalCheck(resp.Message.Content)
	// Both come from the call, never from the JSON the model wrote.
	out.Tokens, out.CostUSD = promptAndReply(resp.Usage), nil
	return out, nil
}

// parseGoalCheck reads the verdict, tolerating fences and prose around it;
// an unreadable reply counts as not met.
func parseGoalCheck(text string) *GoalCheck {
	var out GoalCheck
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		if json.Unmarshal([]byte(text[i:j+1]), &out) == nil {
			out.Reason = strings.TrimSpace(out.Reason)
			out.Impossible = out.Impossible && !out.Met
			return &out
		}
	}
	return &GoalCheck{unread: true, Reason: "the check's reply could not be read: " + firstLine(strings.TrimSpace(text), 120)}
}
