package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// askModel sends a turn's request, whose retries are the provider client's, and
// takes the other ways to an answer while there are any: a prompt that is too
// long is compacted, once, and a model that is not available or whose rate is
// limited is replaced by the next of Config.FallbackModels, for the rest of the
// run. Nothing else changes the model: a request that is refused would be
// refused again. Claude Code keeps the model on a rate limit; the owner of
// OnlyBash decided otherwise (GitHub issue #48).
// sentAt is when the request that was answered went out.
func (e *EngineImpl) askModel(ctx context.Context, st *runState, req *model.Request, deltas *deltaStream) (resp *model.Response, sentAt time.Time, err error) {
	cfg := st.cfg
	var first error // the failure that began the chain
	var others []string
	compacted, from := false, req.Model
	for {
		if err := e.admit(ctx, st, req); err != nil {
			return nil, e.now(cfg), err
		}
		sentAt = e.now(cfg)
		req.HasFallback = st.fallbackLeft()
		e.tellExtraEffort(cfg, st.turn, req)
		resp, err = completeCapped(e.countLost(ctx, cfg, st, req.Model, "", sentAt), cfg.Provider, req, deltas)
		if err == nil {
			if first != nil {
				st.notice = core.SwitchedModel(from, req.Model)
			}
			return resp, sentAt, nil // charge counts it, then it has landed
		}
		st.land()
		if ctx.Err() != nil {
			return nil, sentAt, err
		}
		cfg.Telemetry.RequestFailed(req.Model, taskEffort(cfg), "", err, e.now(cfg).Sub(sentAt))
		if model.ImageRefused(err) && st.tr.refuseImages() {
			st.notice = "A picture was taken out of the conversation: the provider refused it, for its size or as damaged."
			*req = e.turnRequest(cfg, st, e.systemPrompt(cfg, st, e.now(cfg)))
			deltas.restart()
			continue
		}
		again := false
		if model.IsContextOverflow(err) {
			what := fmt.Sprintf("The conversation is still too long for %s after it was summarised to about %d tokens", req.Model, st.contextTokens)
			if !compacted {
				compacted = true
				cerr := e.compactRun(ctx, st, CompactOverflow, "")
				if berr := budgetBreach(st.meter, e.now(cfg)); berr != nil {
					return nil, sentAt, berr
				}
				if errors.Is(cerr, errRefilled) {
					return nil, sentAt, cerr
				}
				if again = cerr == nil; !again {
					what = fmt.Sprintf("The conversation is too long for %s and could not be summarised (%v)", req.Model, cerr)
				}
			}
			err = model.StillTooLong(err, what, "Start a new one with /clear, or pick a model that reads more with /model.")
		}
		if !again {
			switch {
			case first != nil:
				what := err.Error()
				if p := (*model.Problem)(nil); errors.As(err, &p) {
					what = strings.TrimSuffix(p.What, ".") // the advice is said with the first
				}
				others = append(others, req.Model+" ("+truncateBytes(what, 200)+")")
			case errors.Is(err, model.ErrUnavailable):
				first = err
			default:
				return nil, sentAt, err
			}
			next := ""
			if !rateLimited(err) { // which ends the chain, as it begins none
				next = st.nextModel()
			}
			if next == "" {
				if len(others) > 0 {
					first = errs.Errorf("%w · The fallback models did not answer either: %s", first, strings.Join(others, "; "))
				}
				return nil, sentAt, first
			}
			e.emit(cfg, "model.fallback", map[string]any{"from": req.Model, "to": next, "error": err.Error(), "turn": st.turn})
			agent := core.Agent{}
			if cfg.Agent != nil {
				agent = *cfg.Agent
			}
			agent.Model = next
			cfg.PlanModel = ""
			cfg.Agent = &agent // the run's own; a compaction asks it too
		}
		*req = e.turnRequest(cfg, st, e.systemPrompt(cfg, st, e.now(cfg)))
		deltas.restart()
	}
}

// rateLimited reports whether the provider limits the rate. An overloaded
// server, which some clients count as both, is not available.
func rateLimited(err error) bool {
	return errors.Is(err, model.ErrRateLimited) && !errors.Is(err, model.ErrUnavailable)
}

// fallbackLeft reports whether nextModel has one.
func (st *runState) fallbackLeft() bool {
	return slices.ContainsFunc(st.cfg.FallbackModels[min(st.fellBack, len(st.cfg.FallbackModels)):],
		func(m string) bool { return m != agentModel(st.cfg) })
}

// nextModel takes the next model of the chain, "" when there is none.
func (st *runState) nextModel() string {
	for st.fellBack < len(st.cfg.FallbackModels) {
		m := st.cfg.FallbackModels[st.fellBack]
		st.fellBack++
		if m != agentModel(st.cfg) {
			return m
		}
	}
	return ""
}
