package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// approvalDecision is the body for POST /v1/approvals/{id}/decision.
type approvalDecision struct {
	Decision string `json:"decision"`
	By       string `json:"by"`
}

func (s *Server) mountApprovalRoutes(r chi.Router) {
	r.Get("/approvals", s.listApprovals)
	r.Post("/approvals/{approval_id}/decision", s.decideApproval)
	r.Post("/approvals/{approval_id}/answer", s.answerApproval)
	// A question with timeout_seconds: the person is there, wait for them.
	r.Post("/approvals/{approval_id}/hold", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r, "approval_id")
		a, err := s.deps.Store.GetApproval(r.Context(), id)
		if err == nil {
			err = s.decidesAbout(r, a.TaskID)
		}
		if err == nil && a.State != core.ApprovalPending {
			err = errConflict("approval already " + a.State)
		}
		if err != nil {
			respondError(w, r, err)
			return
		}
		s.modes.HoldQuestion(id)
		w.WriteHeader(http.StatusNoContent)
	})
	r.Get("/sessions/{session_id}/blocks", func(w http.ResponseWriter, r *http.Request) {
		blocks := s.modes.AutoBlocks(pathID(r, "session_id"))
		closed := config.HostsClosedBy(nil) // perhaps since the block was listed
		for i := range blocks {
			if closed != "" && blocks[i].Tool == runtime.ToolNetwork {
				blocks[i].Approvable, blocks[i].Reason = false, runtime.ClosedHostReason(closed)
			}
		}
		if blocks == nil {
			blocks = []core.AutoBlock{}
		}
		list(w, "blocks", blocks)
	})
	r.Post("/sessions/{session_id}/blocks/{block_id}/approve", s.onlyPerson(s.approveBlock))
}

// blockApproval is the body for POST /v1/sessions/{id}/blocks/{id}/approve.
type blockApproval struct {
	// Always approves the action for the rest of the session, not once. For
	// a host: in the person's settings, not for this session.
	Always bool `json:"always"`
}

const cannotApprove = "this action cannot be approved here: its text does not say all it does"

// approveBlock lets an action auto mode blocked run (PRD-076).
func (s *Server) approveBlock(w http.ResponseWriter, r *http.Request) {
	var in blockApproval
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	// Before anything is written: a run may have closed the hosts with its own
	// --settings, which are not known here.
	for _, b := range s.modes.AutoBlocks(pathID(r, "session_id")) {
		if b.ID != pathID(r, "block_id") || b.Approvable {
			continue
		}
		if b.Tool == runtime.ToolNetwork {
			respondError(w, r, errConflict(b.Reason))
		} else {
			respondError(w, r, errConflict(cannotApprove))
		}
		return
	}
	if host := s.modes.BlockedHost(pathID(r, "session_id"), pathID(r, "block_id")); host != "" {
		if by := config.HostsClosedBy(nil); by != "" {
			respondError(w, r, errConflict("only listed hosts can be reached, so this one cannot be allowed here ("+by+")"))
			return
		}
		if in.Always {
			if err := config.AllowSandboxHost(host); err != nil {
				respondError(w, r, err)
				return
			}
		}
	}
	if in.Always {
		switch rule, once := s.modes.ClosedPathRule(pathID(r, "session_id"), pathID(r, "block_id")); {
		case once:
			respondError(w, r, errConflict("this path can only be allowed for the session"))
			return
		case rule != "":
			if _, err := config.EditPermissionRule(config.SettingsPath(), "allow", rule, true); err != nil {
				respondError(w, r, err)
				return
			}
		}
	}
	switch found, ok := s.modes.ApproveAutoBlock(pathID(r, "session_id"), pathID(r, "block_id"), in.Always); {
	case !found:
		respondError(w, r, errNotFound("blocked action"))
	case !ok:
		respondError(w, r, errConflict(cannotApprove))
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// approvalAnswer is the body for POST /v1/approvals/{id}/answer.
type approvalAnswer struct {
	// Answers maps each question's text to the answer.
	Answers map[string]string `json:"answers"`
	By      string            `json:"by"`
	// Comment goes with the answer to a permission prompt, where the option
	// that was picked takes one.
	Comment string `json:"comment"`
	// Plan is the plan as the person changed it, with the answer to the
	// question of exit_plan_mode. ClearContext, with the answer that approves
	// it, ends the turn: the client starts a new conversation with the plan.
	Plan         string `json:"plan"`
	ClearContext bool   `json:"clear_context"`
	// PlanComments are the person's comments on lines of the plan. They reach
	// the model with whatever answer they come with.
	PlanComments []core.PlanComment `json:"plan_comments"`
}

// answerApproval answers a question approval (the ask_user_question tool).
// Every question needs a non-empty answer; to decline, post the "denied"
// decision instead.
func (s *Server) answerApproval(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "approval_id")
	var in approvalAnswer
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	existing, err := s.deps.Store.GetApproval(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := s.decidesAbout(r, existing.TaskID); err != nil {
		respondError(w, r, err)
		return
	}
	if existing.Kind != core.ApprovalKindQuestion {
		respondError(w, r, errBadRequest("approval is not a question; use /decision"))
		return
	}
	if existing.State != core.ApprovalPending {
		respondError(w, r, errConflict("approval already "+existing.State))
		return
	}
	answers := map[string]string{}
	for _, q := range existing.Questions {
		a := strings.TrimSpace(in.Answers[q.Question])
		if in.By == "timeout" && q.Kind == "" { // askUserQuestionTimeout
			answers[core.AwayAnswer] = "true"
			if a == "" {
				continue
			}
		}
		if a == "" {
			respondError(w, r, errBadRequest("missing answer for "+strconv.Quote(q.Question)))
			return
		}
		answers[q.Question] = a
	}
	if s.fromProgram(r) {
		for _, q := range existing.Questions {
			if q.Kind == "" {
				answers[core.ProgramAnswer] = "true"
			} else if strings.Contains(answers[q.Question], "don't ask again") { // may be kept for later conversations
				respondError(w, r, NewError(http.StatusForbidden, "only_the_person", onlyThePerson))
				return
			}
		}
	}
	if comment := strings.TrimSpace(in.Comment); comment != "" {
		if !takesComment(existing.Questions, answers) {
			respondError(w, r, errBadRequest("this answer takes no comment"))
			return
		}
		answers[core.CommentAnswer] = comment
	}
	if plan := strings.TrimSpace(in.Plan); plan != "" || in.ClearContext {
		q := &existing.Questions[0]
		if q.Kind != core.QuestionPlan || in.ClearContext && (len(q.Options) == 0 || answers[q.Question] != q.Options[0].Label) {
			respondError(w, r, errBadRequest("plan goes with the answer to a plan, clear_context with its first option"))
			return
		}
		if plan != "" {
			answers[core.PlanAnswer] = plan
		}
		if in.ClearContext {
			answers[core.PlanClearAnswer] = "true"
		}
	}
	if len(in.PlanComments) > 0 {
		if existing.Questions[0].Kind != core.QuestionPlan {
			respondError(w, r, errBadRequest("plan_comments go with the answer to a plan"))
			return
		}
		if text := core.PlanCommentsText(in.PlanComments); text != "" {
			answers[core.PlanCommentsAnswer] = text
		}
	}
	if in.By == "" {
		in.By = "user"
	}
	if err := s.deps.Store.AnswerApproval(r.Context(), id, answers, in.By, core.Now()); err != nil {
		respondError(w, r, err)
		return
	}
	updated, err := s.deps.Store.GetApproval(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func takesComment(qs []core.Question, answers map[string]string) bool {
	return len(qs) == 1 && qs[0].Kind == core.QuestionPermission && slices.ContainsFunc(qs[0].Options, func(o core.QuestionOption) bool {
		return o.Comment && o.Label == answers[qs[0].Question]
	})
}

func (s *Server) listApprovals(w http.ResponseWriter, r *http.Request) {
	approvals, err := s.deps.Store.ListApprovals(r.Context(),
		r.URL.Query().Get("task_id"), r.URL.Query().Get("state"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if approvals == nil {
		approvals = []*core.Approval{}
	}
	list(w, "approvals", approvals)
}

func (s *Server) decideApproval(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "approval_id")
	var in approvalDecision
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	switch in.Decision {
	case core.ApprovalApproved, core.ApprovalDenied:
	default:
		respondError(w, r, errBadRequest("decision must be approved or denied"))
		return
	}
	if in.By == "" {
		in.By = "operator"
	}
	existing, err := s.deps.Store.GetApproval(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := s.decidesAbout(r, existing.TaskID); err != nil {
		respondError(w, r, err)
		return
	}
	if existing.State != core.ApprovalPending {
		respondError(w, r, errConflict("approval already "+existing.State))
		return
	}
	if err := s.deps.Store.DecideApproval(r.Context(), id, in.Decision, in.By, core.Now()); err != nil {
		respondError(w, r, err)
		return
	}
	updated, err := s.deps.Store.GetApproval(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
