package model

import (
	"context"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"time"
)

// SilenceInfo says that a provider has sent nothing for a while.
type SilenceInfo struct {
	Silent time.Duration // how long already
	Left   time.Duration // until the request is given up
	Again  bool          // it is then sent again
	// Another says that another model is asked then (Request.HasFallback).
	// With neither, the turn fails.
	Another bool
	Local   bool // the provider is on this computer: no network is in between
	Over    bool // data came, or the request ended: nothing else is set
}

// SilenceNotifier receives the beginning and the end of each silence. It
// must not block.
type SilenceNotifier func(SilenceInfo)

type silenceNotifierKey struct{}

// WithSilenceNotifier returns a context whose model requests report a
// provider that sends nothing to fn.
func WithSilenceNotifier(ctx context.Context, fn SilenceNotifier) context.Context {
	return context.WithValue(ctx, silenceNotifierKey{}, fn)
}

// silenceAfter is how long a provider may send nothing before a person is
// told: Claude Code's 20 seconds.
var silenceAfter = 20 * time.Second

// connectLimit is how long a connection may take (modelTransport's dialer).
const connectLimit = 30 * time.Second

// silence watches one request, or the stream that answers it, for a time
// without data. One timer serves both the notice and the limit, so that data,
// which comes for each token, only notes the time.
type silence struct {
	say   SilenceNotifier // or nil
	again bool
	other bool // SilenceInfo.Another
	local bool
	end   func() // ends a stream at its limit; nil: the transport has a limit of its own

	began time.Time
	last  atomic.Int64 // when something came, since began
	shown atomic.Bool

	mu    sync.Mutex // guards what follows, and every say
	limit time.Duration
	said  int64 // the last for which the notice was given
	over  bool
	timer *time.Timer
}

func watchSilence(ctx context.Context, req *http.Request, limit time.Duration, again bool, end func()) *silence {
	say, _ := ctx.Value(silenceNotifierKey{}).(SilenceNotifier)
	s := &silence{say: say, again: again, other: silencesOf(ctx).allowed == 0, limit: limit, end: end, began: time.Now(), said: -1}
	s.local = req != nil && OnThisComputer(req.URL.String())
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timer = time.AfterFunc(s.next(0), s.look)
	return s
}

// next is how long until there is something to do after quiet without data.
func (s *silence) next(quiet time.Duration) time.Duration {
	if s.say != nil && quiet < silenceAfter && silenceAfter < s.limit {
		return silenceAfter - quiet
	}
	return s.limit - quiet
}

func (s *silence) look() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	last := s.last.Load()
	quiet := time.Since(s.began) - time.Duration(last)
	if quiet >= s.limit {
		if s.end != nil {
			s.end()
		}
		return
	}
	if s.say != nil && quiet >= silenceAfter && s.said != last {
		s.said = last
		s.shown.Store(true)
		s.say(SilenceInfo{Silent: quiet, Left: s.limit - quiet, Again: s.again, Another: s.other, Local: s.local})
	}
	s.timer.Reset(s.next(quiet))
}

// alive notes that something came, if only a sign of life: the limit starts
// anew, and a notice stays until there is data.
func (s *silence) alive() {
	s.last.Store(int64(time.Since(s.began)))
	if s.shown.Load() {
		s.wake()
	}
}

func (s *silence) wake() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.over {
		s.timer.Reset(s.next(0))
	}
}

// data notes that a part of the answer came: a notice goes.
func (s *silence) data() {
	if !s.shown.Load() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hide()
}

func (s *silence) hide() {
	if s.shown.Swap(false) {
		s.say(SilenceInfo{Over: true})
	}
}

// finished says that the answer is whole: what may still come is no reason
// for a notice.
func (s *silence) finished() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hide()
	s.say = nil
}

func (s *silence) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.over = true
	s.timer.Stop()
	s.hide()
}

// watchAnswer watches req until its answer begins. The transport ends it: a
// connection that is not made, and one on which no answer begins, have
// limits of their own.
func watchAnswer(ctx context.Context, req *http.Request, again bool) (*http.Request, *silence) {
	s := watchSilence(ctx, req, connectLimit, again, nil)
	if s.say == nil {
		return req, s
	}
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) {
		s.mu.Lock()
		s.limit = streamIdleTimeout
		s.last.Store(int64(time.Since(s.began)))
		s.mu.Unlock()
		s.wake()
	}}
	return req.WithContext(httptrace.WithClientTrace(req.Context(), trace)), s
}

// watchStream watches the stream of an answer and closes it at the limit.
func watchStream(ctx context.Context, resp *http.Response, st *streamState) *silence {
	return watchSilence(ctx, resp.Request, streamIdleTimeout, st != nil && !st.last, func() { _ = resp.Body.Close() })
}

// watchedBody tells quiet of each read, for a reader that does not.
type watchedBody struct {
	io.Reader
	quiet *silence
}

func (b *watchedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n > 0 {
		b.quiet.alive()
		b.quiet.data()
	}
	return n, err
}
