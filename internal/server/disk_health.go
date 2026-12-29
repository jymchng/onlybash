package server

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
)

// diskHealth knows whether what the server keeps can be saved. While it
// cannot, everything goes on in memory, each conversation is told once, and
// the daemon does not exit by itself.
type diskHealth struct {
	log *slog.Logger

	mu       sync.Mutex
	err      error                // of the last save; nil: all is saved
	told     map[string]time.Time // session: when
	watchers map[*diskWatcher]struct{}
}

type diskWatcher struct {
	session string
	tell    func(reason, remedy string)
}

// toldFor is how long a session is not told again. A disk that is nearly
// full takes one save and refuses the next.
const toldFor = 10 * time.Minute

// failed notes a save that failed. nil does nothing: only a round of saves
// that all went well says that everything is saved.
func (h *diskHealth) failed(err error) {
	if err == nil {
		return
	}
	h.mu.Lock()
	first := h.err == nil
	h.err = err
	var tell []func()
	for w := range h.watchers {
		if f := h.tellLocked(w); f != nil {
			tell = append(tell, f)
		}
	}
	h.mu.Unlock()
	if first {
		h.log.Warn("cannot save; going on in memory and trying again", "err", err)
	}
	for _, f := range tell {
		f()
	}
}

// saved notes that nothing waits to be saved any more.
func (h *diskHealth) saved() {
	h.mu.Lock()
	was := h.err
	h.err = nil
	h.mu.Unlock()
	if was != nil {
		h.log.Info("everything is saved again")
	}
}

// unsaved reports whether something is in memory only.
func (s *Server) unsaved() bool {
	if len(s.modes.Unsaved()) > 0 || s.workflows.UnstoredStops() > 0 || s.executor != nil && s.executor.stopsWait.Load() > 0 {
		return true
	}
	s.disk.mu.Lock()
	defer s.disk.mu.Unlock()
	return s.disk.err != nil || s.transcripts.Len() > 0
}

// Unsaved says why something is in memory only, and what to do, or "".
func (s *Server) Unsaved() (reason, remedy string) {
	if !s.unsaved() {
		return "", ""
	}
	s.disk.mu.Lock()
	defer s.disk.mu.Unlock()
	if reason, remedy = disk.Why(s.disk.err); reason == "" {
		reason, remedy = "it could not be written", "look at daemon.log"
	}
	return reason, remedy
}

// watch calls tell when the session has to be told, now or later, until stop.
func (h *diskHealth) watch(session string, tell func(reason, remedy string)) (stop func()) {
	w := &diskWatcher{session, tell}
	h.mu.Lock()
	if h.watchers == nil {
		h.watchers = map[*diskWatcher]struct{}{}
	}
	h.watchers[w] = struct{}{}
	f := h.tellLocked(w)
	h.mu.Unlock()
	if f != nil {
		f()
	}
	return func() {
		h.mu.Lock()
		delete(h.watchers, w)
		h.mu.Unlock()
	}
}

func (h *diskHealth) tellLocked(w *diskWatcher) func() {
	if h.err == nil {
		return nil
	}
	now := time.Now()
	if at, ok := h.told[w.session]; ok && now.Sub(at) < toldFor {
		h.told[w.session] = now // still the same trouble
		return nil
	}
	if h.told == nil {
		h.told = map[string]time.Time{}
	}
	h.told[w.session] = now
	reason, remedy := disk.Why(h.err)
	if reason == "" {
		reason, remedy = h.err.Error(), "see to that"
	}
	return func() { w.tell(reason, remedy) }
}

// saveEvery is how often the store, and what could not be saved, is saved.
const saveEvery = 5 * time.Second

// saveTranscripts is saveRound for a server whose store is not a file.
func (s *Server) saveTranscripts(ctx context.Context) {
	t := time.NewTicker(saveEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.saveRound(nil)
		}
	}
}

// saveRound ends a round of saves: stateErr is what the store said. It writes
// the transcripts that wait.
func (s *Server) saveRound(stateErr error) {
	trErr := s.transcripts.Retry()
	s.disk.failed(stateErr)
	s.disk.failed(trErr)
	if stateErr == nil && trErr == nil {
		s.disk.saved()
	}
}
