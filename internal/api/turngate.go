package api

import (
	"context"

	"github.com/jymchng/onlybash/internal/core"
)

// CapabilitySessionWake says the server itself starts a turn when an idle
// session's background work ends, so clients must not (PRD-065).
const CapabilitySessionWake = "session_wake"

// TurnGate orders the turns of each session.
type TurnGate interface {
	// Submit runs create, which stores task or returns the task an earlier
	// request made, while no other turn is being created in its session. For
	// a wake that needs no turn it returns the session's newest task instead.
	Submit(ctx context.Context, task *core.Task, create func() (*core.Task, error)) (*core.Task, error)
	// WakeHeld reports whether the session's pending notices wait for its
	// next prompt.
	WakeHeld(ctx context.Context, sessionID string) bool
}

// SetTurnGate installs the server's turn gate.
func (s *Server) SetTurnGate(g TurnGate) { s.turns = g }
