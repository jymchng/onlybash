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

// KeptGoal is the /goal of a session that goes on without a terminal: whoever
// started the turn, it does not end before a check says that the goal is met.
type KeptGoal interface {
	// Now is the goal as it is stored, nil for none that this server drives
	// now: cleared, paused, or taken over by a terminal during the turn.
	Now(ctx context.Context) *core.SessionGoal
	// Checked takes what a check of g said, or why there was none. idle: the
	// turn ends unmet, since the last answers used no tool.
	Checked(ctx context.Context, g *core.SessionGoal, res *GoalCheck, idle bool, err error)
	// Broke says what kind of failure (model.Failure) ended the turn.
	Broke(failure string)
}

// keptGoal is the session's goal to check now. While background agents work on
// it there is none: judging now would only make the model start more of them,
// and the turn that hears of their end checks it.
func keptGoal(ctx context.Context, cfg *Config) *core.SessionGoal {
	if cfg.KeptGoal == nil || cfg.Session == nil || isSubagent(cfg) || cfg.Shells.RunningAgents(cfg.Session.ID) > 0 {
		return nil
	}
	return cfg.KeptGoal.Now(ctx)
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
	if st.goal.ended || ctx.Err() != nil {
		return "", nil
	}
	var kept *core.SessionGoal
	if goal == "" {
		if kept = keptGoal(ctx, cfg); kept == nil {
			return "", nil
		}
		goal = kept.Condition
	}
	st.goal.checks++
	since := st.startedAt
	if kept != nil {
		st.goal.checks, since = kept.Turns+1, kept.SetAt // also of the turns before this one
	}
	spent := e.now(cfg).Sub(since).Round(time.Second)
	asked := fmt.Sprintf("%s\n(Spent on it so far: %s · turns: %d)", goal, spent, st.goal.checks)
	res, err := CheckGoal(telemetry.For(ctx, "goal"), func(ctx context.Context, req model.Request) (*model.Response, error) {
		return e.meteredComplete(ctx, cfg, st, req)
	}, agentModel(cfg), st.tr, asked)
	if ctx.Err() != nil {
		return "", nil // the loop says why it was stopped
	}
	if err != nil && kept != nil { // the turn's answer stands
		cfg.KeptGoal.Checked(ctx, kept, nil, false, err)
		return "", nil
	}
	if err != nil {
		return "", errs.Errorf("whether the goal is met could not be checked: %w", err)
	}
	if st.goal.unread++; !res.unread {
		st.goal.unread = 0
	}
	idle := !res.Met && !res.Impossible && st.goal.idle >= stopHookRow()
	st.goal.idle++
	over := res.Met || res.Impossible || idle
	data := map[string]any{"goal": goal, "met": res.Met, "limit": res.Limit, "impossible": res.Impossible, "idle": idle,
		"reason": res.Reason, "turns": st.goal.checks, "elapsed_ms": spent.Milliseconds()}
	if kept != nil {
		cfg.KeptGoal.Checked(ctx, kept, res, idle, nil)
		data["kept"] = true
	}
	e.emit(cfg, "goal.checked", data)
	switch {
	case over:
		st.goal.ended = kept == nil // a person may set another one in this turn
		return "", nil
	case st.goal.unread >= goalUnread && kept != nil:
		cfg.KeptGoal.Checked(ctx, kept, nil, false, errs.Errorf("%s", res.Reason))
		return "", nil
	case st.goal.unread >= goalUnread:
		return "", errs.Errorf("whether the goal is met could not be checked %d times in a row: %s", goalUnread, res.Reason)
	}
	return core.GoalTurn(goal, res.Reason), nil
}
