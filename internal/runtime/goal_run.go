package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// goalUnread is how many checks in a row may have no verdict that can be read.
const goalUnread = 3

// runGoal is the /goal of an onlybash -p run (core.MetaGoal). Nobody is there
// to start the next turn, so the run itself goes on until a check ends it.
type runGoal struct {
	checks int
	unread int // checks in a row without a verdict
	idle   int // continuations since the last tool call, as with Stop hooks
	ended  bool
}

func goalOf(cfg *Config) string {
	if cfg.Task == nil || isSubagent(cfg) {
		return ""
	}
	return strings.TrimSpace(cfg.Task.Metadata[core.MetaGoal])
}

// notDone asks, when the model is about to finish with answer last, whether
// it may: the Stop hooks first, then the check of the run's goal. It returns
// the message that keeps the run going, or "" to finish.
func (e *EngineImpl) notDone(ctx context.Context, cfg *Config, st *runState, last string) (string, error) {
	if cfg.Hooks != nil {
		if more, ended := e.stopHook(ctx, cfg, st, last); more != "" || ended {
			return more, nil
		}
	}
	goal := goalOf(cfg)
	if goal == "" || st.goal.ended || ctx.Err() != nil {
		return "", nil
	}
	st.goal.checks++
	spent := e.now(cfg).Sub(st.startedAt).Round(time.Second)
	asked := fmt.Sprintf("%s\n(Spent on it so far: %s · turns: %d)", goal, spent, st.goal.checks)
	res, err := CheckGoal(telemetry.For(ctx, "goal"), func(ctx context.Context, req model.Request) (*model.Response, error) {
		return e.meteredComplete(ctx, cfg, st, req)
	}, agentModel(cfg), st.tr, asked)
	if ctx.Err() != nil {
		return "", nil // the loop says why it was stopped
	}
	if err != nil {
		return "", errs.Errorf("whether the goal is met could not be checked: %w", err)
	}
	if st.goal.unread++; !res.unread {
		st.goal.unread = 0
	}
	idle := !res.Met && !res.Impossible && st.goal.idle >= stopHookRow()
	st.goal.idle++
	st.goal.ended = res.Met || res.Impossible || idle
	e.emit(cfg, "goal.checked", map[string]any{"goal": goal, "met": res.Met, "limit": res.Limit, "impossible": res.Impossible, "idle": idle,
		"reason": res.Reason, "turns": st.goal.checks, "elapsed_ms": spent.Milliseconds()})
	switch {
	case st.goal.ended:
		return "", nil
	case st.goal.unread >= goalUnread:
		return "", errs.Errorf("whether the goal is met could not be checked %d times in a row: %s", goalUnread, res.Reason)
	}
	return core.GoalTurn(goal, res.Reason), nil
}
