package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// signInEvery is how long a server has to wait before the person is asked to
// sign in to it once more, whatever they answered.
const signInEvery = time.Hour

type signInKey struct{}

// WithSignIn says that a person is there who can sign in to a server in a
// browser. The asker of ctx shows them a Form with SignIn.
func WithSignIn(ctx context.Context) context.Context {
	return context.WithValue(ctx, signInKey{}, true)
}

// signIn is the question to sign in to one server.
type signIn struct {
	open chan struct{} // holds one while the question is open
	last time.Time
}

func wantsSignIn(err error) bool {
	var no refusedError
	return errors.Is(err, ErrSignInAgain) || errors.As(err, &no) && no.status == http.StatusUnauthorized
}

// callSigned is a call to a server with OAuth: when it wants a sign-in the
// person is asked, and the call, which it refused, is sent once more.
func (m *Manager) callSigned(ctx context.Context, e *Entry, dir, tool string, args json.RawMessage, call func() (*CallResult, error)) (*CallResult, error) {
	if ctx.Value(signInKey{}) == nil {
		return call()
	}
	before := m.signedIn(e.Name)
	res, err := call()
	if !wantsSignIn(err) || !m.askSignIn(ctx, e, before) {
		return res, err
	}
	return m.callNew(ctx, e, dir, tool, args)
}

// signedIn is when the token of a server was stored.
func (m *Manager) signedIn(name string) time.Time {
	t, _, _ := newAuthStore(m.home()).get(name)
	return t.UpdatedAt
}

// askSignIn reports whether there is a token that is newer than before. Calls
// at the same time share one question.
func (m *Manager) askSignIn(ctx context.Context, e *Entry, before time.Time) bool {
	ask, _ := ctx.Value(askerKey{}).(Asker)
	if ask == nil {
		return false
	}
	m.mu.Lock()
	s := m.signIns[e.Name]
	if s == nil {
		s = &signIn{open: make(chan struct{}, 1)}
		if m.signIns == nil {
			m.signIns = map[string]*signIn{}
		}
		m.signIns[e.Name] = s
	}
	m.mu.Unlock()
	select {
	case s.open <- struct{}{}:
		defer func() { <-s.open }()
	case <-ctx.Done():
		return false
	}
	if m.signedIn(e.Name).After(before) {
		return true
	}
	if !s.last.IsZero() && time.Since(s.last) < signInEvery {
		return false
	}
	f := &Form{SignIn: e.Shown().URL}
	_, ok := ask(ctx, f)
	if f.Asked {
		s.last = time.Now()
	}
	return ok && m.signedIn(e.Name).After(before)
}
