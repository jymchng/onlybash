package model

import (
	"context"
	"strings"
	"sync/atomic"
	"time"
)

// A provider that is silent, before its answer or in it, is asked once more
// and no more, as in Claude Code: each try costs the whole time-out, and one
// that did not help twice rarely does. A person would sit there for most of
// an hour, and an unattended run would spend its time on it. Where another
// model can take over, it does so at once.

// silences counts the silences of one request.
type silences struct {
	allowed int32 // how many of them are followed by another try
	n       atomic.Int32
}

type silencesKey struct{}

// countSilences returns a context in which req's silences are counted.
func countSilences(ctx context.Context, req Request) context.Context {
	s := &silences{allowed: 1}
	if req.HasFallback {
		s.allowed = 0
	}
	return context.WithValue(ctx, silencesKey{}, s)
}

func silencesOf(ctx context.Context) *silences {
	if s, ok := ctx.Value(silencesKey{}).(*silences); ok {
		return s
	}
	return &silences{allowed: 1}
}

// again reports whether the request is sent again after a silence now.
func (s *silences) again() bool { return s.n.Load() < s.allowed }

// add counts one and reports whether the request is sent again.
func (s *silences) add() (times int, again bool) {
	n := s.n.Add(1)
	return int(n), n <= s.allowed
}

// silentError is a request that was given up because nothing came. Another
// model may answer, so it is ErrUnavailable too.
type silentError struct {
	waited time.Duration
	times  int // so often by now; 0: not counted yet
}

func (e *silentError) Error() string {
	s := "the provider sent nothing for " + strings.TrimSuffix(e.waited.String(), "m0s")
	if strings.HasSuffix(e.waited.String(), "m0s") {
		s += "m"
	}
	if e.times > 1 {
		s += ", twice"
	}
	return s
}

// Unwrap does not have net/http's time-out: that is a
// context.DeadlineExceeded, which says that the run's own time is up.
func (e *silentError) Unwrap() error { return errDown }

// problem says it for a person.
func (e *silentError) problem() *Problem {
	return &Problem{
		What: "T" + strings.TrimPrefix(e.Error(), "t"),
		Do: "Check the network, or pick another model with /model. If a gateway holds an answer back until it is whole, " +
			"or a model takes long to load, raise API_TIMEOUT_MS.",
		cause: e,
	}
}

// silentAnswer reports whether err is a request whose answer did not begin
// in time, on a connection that was there (net/http has no error for it).
func silentAnswer(err error) bool {
	s := err.Error()
	return strings.Contains(s, "timeout awaiting response headers") || strings.Contains(s, "exceeded while awaiting headers")
}
