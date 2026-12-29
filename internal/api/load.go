package api

// Limits on what is served at once (card #290). They are far above what one
// person's terminals, agents and scripts use; beyond them the server says so
// at once instead of queueing without end or running out of memory.

import (
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/jymchng/onlybash/internal/calls"
)

const (
	defaultMaxRequests = 2048 // being answered
	defaultMaxStreams  = 4096 // open event streams
	defaultMaxTurns    = 2048 // running
	// overloadRetryMS is the retry_after_ms of a refusal.
	overloadRetryMS = 1000
)

// load counts what is served now.
type load struct {
	requests, streams                 atomic.Int64
	maxRequests, maxStreams, maxTurns int64
}

// limitLoad refuses a request or stream beyond the limits.
func (s *Server) limitLoad(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/runtime/") {
			next.ServeHTTP(w, r) // how a client finds out that the daemon is there
			return
		}
		open, limit, what := &s.load.requests, s.load.maxRequests, "requests"
		if strings.HasSuffix(r.URL.Path, "/events/stream") {
			open, limit, what = &s.load.streams, s.load.maxStreams, "event streams"
		}
		defer open.Add(-1)
		if open.Add(1) > limit {
			refuseOverload(w, what)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refuseTurn answers 503 when too many turns run to start another.
func (s *Server) refuseTurn(w http.ResponseWriter, r *http.Request) bool {
	if s.ActiveTasks == nil || int64(s.ActiveTasks()) < s.load.maxTurns {
		return false
	}
	refuseOverload(w, "turns")
	return true
}

func refuseOverload(w http.ResponseWriter, what string) {
	refuseBusy(w, "the server has too many "+what+" at once; nothing was done, try again shortly")
}

// refuseBusy has the client send the request again after a moment.
func refuseBusy(w http.ResponseWriter, why string) { refuseFor(w, overloadRetryMS, why) }

func refuseFor(w http.ResponseWriter, ms int, why string) {
	calls.SetHeader(w.Header(), "Retry-After", strconv.Itoa((ms+999)/1000))
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]any{
		"code":           "overloaded",
		"message":        why,
		"retry_after_ms": ms,
	}})
}
