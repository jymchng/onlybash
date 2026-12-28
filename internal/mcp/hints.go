package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
)

// Hints are what a server says about a tool in its annotations. They are the
// server's word: they decide what runs side by side and what is sent again,
// and never what is allowed.
type Hints struct {
	ReadOnly   bool `json:"readOnlyHint,omitempty"`
	Idempotent bool `json:"idempotentHint,omitempty"`
}

// UnmarshalJSON takes true alone for true: odd annotations are no reason to
// lose the tool.
func (h *Hints) UnmarshalJSON(data []byte) error {
	var a map[string]any
	_ = json.Unmarshal(data, &a)
	h.ReadOnly, h.Idempotent = a["readOnlyHint"] == true, a["idempotentHint"] == true
	return nil
}

// repeatable reports whether a second call does no more than one.
func (h Hints) repeatable() bool { return h.ReadOnly || h.Idempotent }

// unsentError is a connection that was gone before the request was sent.
type unsentError struct{ error }

func (e unsentError) Unwrap() error { return e.error }

// lostDuring reports whether the connection broke while a call may have been
// at work.
func lostDuring(ctx context.Context, err error) bool {
	var rpc *rpcError
	var bad faultError
	var no refusedError
	var unsent unsentError
	var dial *net.OpError
	switch {
	case err == nil, ctx.Err() != nil, errors.Is(err, ErrSignInAgain),
		errors.As(err, &rpc), errors.As(err, &bad), errors.As(err, &no), errors.As(err, &unsent):
		return false
	}
	return !errors.As(err, &dial) || dial.Op != "dial"
}

// maybeDoneError is a lost connection whose call may have had its effect.
type maybeDoneError struct{ error }

func (e maybeDoneError) Unwrap() error { return e.error }

func (e maybeDoneError) Error() string {
	return e.error.Error() + ". The connection was lost during the call, and the call may have been done: look before you make it again"
}

// again answers a call whose connection was lost. One that does no more when
// it is made twice, or that never left, is made once more over a new
// connection.
func (m *Manager) again(ctx context.Context, e *Entry, dir string, t *Tool, args json.RawMessage, res *CallResult, err error) (*CallResult, error) {
	var unsent unsentError
	lost := lostDuring(ctx, err)
	if lost && t.Hints.repeatable() || ctx.Err() == nil && errors.As(err, &unsent) {
		res, err = m.callNew(ctx, e, dir, t.Name, args)
		lost = lostDuring(ctx, err) && !t.Hints.repeatable()
	}
	if lost {
		return nil, maybeDoneError{err}
	}
	return res, err
}
