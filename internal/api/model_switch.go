package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// ModelSwitch is a change of a conversation's model that somebody asked for.
type ModelSwitch struct {
	From, To  string
	Requested string // as asked for; "" is the agent's own
	Provider  string // of To
	Source    string // command, picker or sdk
	Confirmed bool   // the person said yes to the hooks' question
	Question  string // what the client asks the person unless a hook allows the switch
}

// ModelSwitchAnswer is what the PreModelSwitch hooks said.
type ModelSwitchAnswer struct {
	Refused  bool
	Ask      bool // until the person confirms it
	Reason   string
	Messages []string // for the person
}

// ModelSwitchHooks run the hooks around a change of model.
type ModelSwitchHooks interface {
	BeforeModelSwitch(ctx context.Context, session *core.Session, sw ModelSwitch) ModelSwitchAnswer
	AfterModelSwitch(ctx context.Context, session *core.Session, sw ModelSwitch)
}

// SetModelSwitchHooks installs them.
func (s *Server) SetModelSwitchHooks(h ModelSwitchHooks) { s.modelSwitch = h }

// Codes of a refused change of model.
const (
	codeModelBlocked = "model_switch_blocked"
	codeModelAsk     = "model_switch_ask"
)

// InterruptedBy says how a turn was stopped.
type InterruptedBy struct {
	Reason string // stop, permission_denied, rewind or other
	Via    string // terminal or client
}

// interruptedBy reads it from a request; ok is false when the client is
// leaving, which is no interrupt.
func interruptedBy(r *http.Request) (by InterruptedBy, ok bool) {
	by = InterruptedBy{Reason: "stop", Via: "client"}
	switch reason := r.URL.Query().Get("reason"); reason {
	case "exit":
		return by, false
	case "permission_denied", "rewind", "other":
		by.Reason = reason
	}
	if r.URL.Query().Get("via") == "terminal" {
		by.Via = "terminal"
	}
	return by, true
}

// switchOf is the change of model that a request makes, or nil.
func (s *Server) switchOf(ctx context.Context, id string, model, provider *string, source string, confirmed bool, question string) (*core.Session, *ModelSwitch, error) {
	if model == nil || s.modelSwitch == nil {
		return nil, nil, nil
	}
	sess, err := s.deps.Store.GetSession(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	sw := &ModelSwitch{From: sess.Model, To: *model, Requested: *model, Provider: sess.Provider, Source: "sdk", Confirmed: confirmed, Question: question}
	if source == "command" || source == "picker" {
		sw.Source = source
	}
	if provider != nil {
		sw.Provider = *provider
	}
	if sw.From == "" || sw.To == "" || sw.Provider == "" {
		if agent, err := s.deps.Store.GetAgent(ctx, sess.AgentID); err == nil {
			sw.From, sw.To, sw.Provider = firstNonEmpty(sw.From, agent.Model), firstNonEmpty(sw.To, agent.Model), firstNonEmpty(sw.Provider, agent.Provider)
		}
	}
	if sw.From == sw.To {
		return nil, nil, nil
	}
	return sess, sw, nil
}

// refusedSwitch is the error for a change that the hooks did not let through.
func refusedSwitch(a ModelSwitchAnswer) *apiError {
	e := &apiError{Status: http.StatusConflict, Code: codeModelBlocked, Message: "A PreModelSwitch hook blocked the switch: " + a.Reason}
	if a.Ask {
		e.Code, e.Message = codeModelAsk, firstNonEmpty(a.Reason, "A PreModelSwitch hook asks you to confirm the switch.")
	}
	if len(a.Messages) > 0 {
		e.Message += "\n" + strings.Join(a.Messages, "\n")
	}
	return e
}
