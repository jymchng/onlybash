package model

import (
	"context"
	"fmt"
	"sync"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// ScriptStep is one scripted reply of a Script provider. Phase, when set,
// matches only requests whose system prompt carries the goal-flow marker
// "[goal-flow phase: <Phase>]" (PRD-027); empty matches any request.
type ScriptStep struct {
	Phase     string
	Text      string
	ToolCalls []ToolCall
	// Block makes the request wait until its context ends (a run that is
	// still working when the daemon stops).
	Block bool
	// Err, when set, is returned instead of a reply.
	Err error
	// Calls, when set, computes the tool calls from the request (a script
	// that must name ids the run generated).
	Calls func(req Request) []ToolCall
}

// Script is a deterministic provider for workflow tests: each request is
// answered by the first unused step whose phase matches. With no step left
// it answers an empty text turn. Tool call ids are filled in when empty.
type Script struct {
	mu       sync.Mutex
	steps    []ScriptStep
	used     []bool
	requests []Request
	phases   []string
	n        int
}

var phaseMarker = lazyregexp.New(`\[goal-flow phase: ([a-z_]+)\]`)

// NewScript returns a Script replaying steps.
func NewScript(steps ...ScriptStep) *Script {
	return &Script{steps: steps, used: make([]bool, len(steps))}
}

// Name identifies the provider.
func (s *Script) Name() string { return "script" }

// PhaseOf is the goal-flow phase a request's system prompt names, if any.
func PhaseOf(req Request) string {
	if m := phaseMarker.FindStringSubmatch(req.System); m != nil {
		return m[1]
	}
	return ""
}

// Complete answers with the next matching step.
func (s *Script) Complete(ctx context.Context, req Request) (*Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Judge {
		return JudgeAllows()
	}
	phase := PhaseOf(req)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, cloneRequest(req))
	s.phases = append(s.phases, phase)
	for i, st := range s.steps {
		if s.used[i] || (st.Phase != "" && st.Phase != phase) {
			continue
		}
		s.used[i] = true
		if st.Block {
			s.mu.Unlock()
			<-ctx.Done()
			s.mu.Lock()
			return nil, ctx.Err()
		}
		if st.Err != nil {
			return nil, st.Err
		}
		calls := cloneToolCalls(st.ToolCalls)
		if st.Calls != nil {
			calls = append(calls, st.Calls(req)...)
		}
		for j := range calls {
			if calls[j].ID == "" {
				s.n++
				calls[j].ID = fmt.Sprintf("call_%d", s.n)
			}
		}
		resp := &Response{Message: Message{Role: RoleAssistant, Content: st.Text, ToolCalls: calls}, Model: req.Model, StopReason: "end_turn"}
		if len(calls) > 0 {
			resp.StopReason = "tool_use"
		}
		return resp, nil
	}
	return &Response{Message: Message{Role: RoleAssistant}, StopReason: "end_turn", Model: req.Model}, nil
}

// Requests returns a copy of every request so far.
func (s *Script) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Request, len(s.requests))
	for i, r := range s.requests {
		out[i] = cloneRequest(r)
	}
	return out
}

// Phases lists the phase of each request so far ("" outside goal-flow).
func (s *Script) Phases() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.phases...)
}

// Remaining counts unused steps.
func (s *Script) Remaining() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, u := range s.used {
		if !u {
			n++
		}
	}
	return n
}
