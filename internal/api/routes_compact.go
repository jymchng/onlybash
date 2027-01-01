package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// SessionCompactor summarises a session's transcript in place (see
// runtime.Compact).
type SessionCompactor func(ctx context.Context, sessionID string, in *CompactRequest) (*runtime.CompactResult, error)

// ErrNoSuchPrompt: the conversation is not the one the prompt was chosen in.
var ErrNoSuchPrompt = errors.New("the conversation has changed since; /rewind lists its prompts")

// ErrSummarizedPrompt: a summary stands for the prompt already.
var ErrSummarizedPrompt = errors.New("this prompt is summarized already; rewind to it, or choose a later one")

// SetSessionCompactor installs the handler for POST /v1/sessions/{id}/compact.
func (s *Server) SetSessionCompactor(fn SessionCompactor) { s.compact = fn }

// CompactRequest is the optional body for POST /v1/sessions/{id}/compact.
type CompactRequest struct {
	// Instructions, if any, steer the summary.
	Instructions string `json:"instructions"`
	// Part summarizes the messages "from" Prompt on, or "up_to" it, and
	// leaves the others as they are; "" is the whole conversation. Prompt is
	// a number of GET /v1/sessions/{id}/rewind, and TaskID its task there.
	Part   runtime.CompactPart `json:"part"`
	Prompt int                 `json:"prompt"`
	TaskID string              `json:"task_id"`
	// Whole: Prompt is a number of the whole conversation (?whole=true).
	Whole bool `json:"whole"`
}

func (s *Server) compactSession(w http.ResponseWriter, r *http.Request) {
	if config.CompactDisabled() {
		respondError(w, r, errConflict("compaction is turned off (DISABLE_COMPACT)"))
		return
	}
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	var in CompactRequest
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			respondError(w, r, err)
			return
		}
	}
	switch in.Part {
	case "", runtime.CompactFrom, runtime.CompactUpTo:
	default:
		respondError(w, r, errBadRequest("part must be from or up_to"))
		return
	}
	if (in.Part != "") != (in.Prompt > 0) {
		respondError(w, r, errBadRequest("part and prompt go together"))
		return
	}
	if s.compact == nil {
		respondError(w, r, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "compaction is not available on this server"})
		return
	}
	// A running task owns the transcript; compacting under it would race
	// its writes. The run compacts itself when it needs to.
	tasks, err := s.deps.Store.ListTasks(r.Context(), store.TaskFilter{SessionID: id})
	if err != nil {
		respondError(w, r, err)
		return
	}
	for _, t := range tasks {
		if !t.State.Terminal() {
			respondError(w, r, errConflict("a task is still running in this session; wait for it to finish"))
			return
		}
	}
	res, err := s.compact(r.Context(), id, &in)
	if errors.Is(err, runtime.ErrNothingToCompact) || errors.Is(err, runtime.ErrNotSmaller) || errors.Is(err, runtime.ErrCompactBlocked) || errors.Is(err, ErrNoSuchPrompt) || errors.Is(err, ErrSummarizedPrompt) {
		ae := errConflict(err.Error())
		ae.Usage = compactUsage(err)
		respondError(w, r, ae)
		return
	}
	if u := compactUsage(err); u != nil {
		respondError(w, r, &apiError{Status: http.StatusInternalServerError, Code: "internal", Message: err.Error(), Usage: u})
		return
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// compactUsage is what a failed compaction used; nil when no reply came.
func compactUsage(err error) *runtime.CompactUsage {
	var failed *runtime.CompactError
	if errors.As(err, &failed) {
		return &failed.Usage
	}
	return nil
}

// GoalChecker judges a /goal condition against a session's transcript.
type GoalChecker func(ctx context.Context, sessionID, goal string) (*runtime.GoalCheck, error)

// SetGoalChecker installs the handler for POST /v1/sessions/{id}/goal/check.
func (s *Server) SetGoalChecker(fn GoalChecker) { s.goalCheck = fn }

type goalBody struct {
	Goal string `json:"goal"`
}

func (s *Server) checkGoal(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	var in goalBody
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if in.Goal == "" {
		respondError(w, r, errBadRequest("goal is required"))
		return
	}
	if s.goalCheck == nil {
		respondError(w, r, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "goal checks are not available on this server"})
		return
	}
	res, err := s.goalCheck(r.Context(), id, in.Goal)
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// maxGoalCondition bounds a /goal condition (it is sent to the model on
// every check), in characters.
const maxGoalCondition = 8000

// decodeGoal reads and validates a goal body.
//
// With "hand_over" the server drives the goal from now on. An older one
// refuses the field, so no goal is left with nobody to drive it.
func (s *Server) decodeGoal(w http.ResponseWriter, r *http.Request) (*core.SessionGoal, bool, error) {
	var body struct {
		core.SessionGoal
		HandOver bool `json:"hand_over"`
	}
	in := &body.SessionGoal
	if err := decodeJSON(w, r, &body); err != nil {
		return nil, false, err
	}
	in.Condition = strings.TrimSpace(in.Condition)
	switch {
	case in.Condition == "":
		return nil, false, errBadRequest("condition is required")
	case utf8.RuneCountInString(in.Condition) > maxGoalCondition:
		return nil, false, errBadRequest(fmt.Sprintf("condition must be at most %d characters", maxGoalCondition))
	case in.Turns < 0 || in.Tokens < 0:
		return nil, false, errBadRequest("turns and tokens must not be negative")
	}
	switch in.Status {
	case "":
		in.Status = core.GoalActive
	case core.GoalActive, core.GoalChecking, core.GoalPaused:
	default:
		return nil, false, errBadRequest("status must be active, checking or paused")
	}
	if body.HandOver && s.GoalKept == nil {
		return nil, false, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "this server drives no goals"}
	}
	if body.Driver == core.GoalKept {
		return nil, false, errBadRequest("driver names the server: use hand_over")
	}
	return in, body.HandOver, nil
}

// putGoal sets or replaces the session's goal (PUT /v1/sessions/{id}/goal).
func (s *Server) putGoal(w http.ResponseWriter, r *http.Request) {
	in, handOver, err := s.decodeGoal(w, r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	now := time.Now().UTC()
	if in.SetAt.IsZero() {
		in.SetAt = now
	}
	in.SetAt, in.UpdatedAt = in.SetAt.UTC(), now
	if handOver {
		in.Driver = core.GoalKept
	}
	sess, err := s.updateSessionGoal(r.Context(), pathID(r, "session_id"), func(*core.SessionGoal) (*core.SessionGoal, error) { return in, nil })
	if err != nil {
		respondError(w, r, err)
		return
	}
	if handOver {
		s.GoalKept(sess.ID)
	}
	writeJSON(w, http.StatusOK, sess.Goal)
}

// patchGoal updates the progress (status, turns, tokens) of the goal that is
// stored now. It never recreates one: when the goal was cleared, or another
// driver or condition replaced it, it answers 409 and the caller stops.
func (s *Server) patchGoal(w http.ResponseWriter, r *http.Request) {
	in, handOver, err := s.decodeGoal(w, r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	sess, err := s.updateSessionGoal(r.Context(), pathID(r, "session_id"), func(cur *core.SessionGoal) (*core.SessionGoal, error) {
		if cur == nil || cur.Condition != in.Condition || cur.Driver != in.Driver {
			return nil, &apiError{Status: http.StatusConflict, Code: "conflict", Message: "the session's goal was cleared or replaced"}
		}
		next := *cur
		next.Status, next.Turns, next.Tokens, next.UpdatedAt = in.Status, in.Turns, in.Tokens, time.Now().UTC()
		if handOver {
			next.Driver = core.GoalKept
			if next.Status == core.GoalChecking { // by who hands it over, and nobody hears the answer
				next.Status = core.GoalActive
			}
		}
		return &next, nil
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	if handOver {
		s.GoalKept(sess.ID)
	}
	writeJSON(w, http.StatusOK, sess.Goal)
}

// deleteGoal clears the session's goal; clearing none is not an error.
func (s *Server) deleteGoal(w http.ResponseWriter, r *http.Request) {
	clear := func(*core.SessionGoal) (*core.SessionGoal, error) { return nil, nil }
	if _, err := s.updateSessionGoal(r.Context(), pathID(r, "session_id"), clear); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// updateSessionGoal replaces the session's goal with change(current),
// retrying when a heartbeat bumps the version in between, so a change is
// always decided on the goal it replaces.
func (s *Server) updateSessionGoal(ctx context.Context, id string, change func(*core.SessionGoal) (*core.SessionGoal, error)) (*core.Session, error) {
	for attempt := 0; ; attempt++ {
		sess, err := s.deps.Store.GetSession(ctx, id)
		if err != nil {
			return nil, err
		}
		goal, err := change(sess.Goal)
		if err != nil {
			return nil, err
		}
		if goal == nil && sess.Goal == nil {
			return sess, nil
		}
		sess.Goal = goal
		err = s.deps.Store.UpdateSession(ctx, sess, sess.Version)
		if err == nil {
			sess.Version++
			return sess, nil
		}
		if !errors.Is(err, store.ErrConflict) || attempt >= 3 {
			return nil, err
		}
	}
}
