package server

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// watched are the conversations of which look must know who has them open.
func (l *leaving) watched() []string {
	return l.srv.executor.monitored(l.srv.shells.RunningScripts())
}

// leaving ends the workflow scripts (PRD-081) and the monitors of a conversation
// that nobody has open any more: they would go on costing money unseen. One
// that was sent to the background keeps them.
type leaving struct {
	srv  *Server
	stop chan struct{}
	once sync.Once

	mu sync.Mutex
	// said is when a terminal said that it leaves a conversation, unseen since
	// when none has it open.
	said, unseen map[string]time.Time
}

const (
	leavingEvery = time.Second
	// leavingOther is how long another terminal has to show that it still has
	// the conversation open; one that leaves closes its stream within that.
	leavingOther = 5 * time.Second
	// leavingGone is how long no terminal may be there without a word: one that
	// lost its connection is back by then.
	leavingGone = 60 * time.Second
)

func newLeaving(s *Server) *leaving {
	l := &leaving{srv: s, stop: make(chan struct{}), said: map[string]time.Time{}, unseen: map[string]time.Time{}}
	go func() {
		tick := time.NewTicker(leavingEvery)
		defer tick.Stop()
		for {
			select {
			case <-l.stop:
				return
			case now := <-tick.C:
				if ids := l.watched(); len(ids) > 0 {
					l.look(ids, now)
				}
			}
		}
	}()
	return l
}

func (l *leaving) close() error {
	l.once.Do(func() { close(l.stop) })
	return nil
}

// left notes that a terminal leaves the conversation.
func (l *leaving) left(sessionID string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.said[sessionID] = time.Now()
	l.mu.Unlock()
}

// back forgets what was noted before the person typed a turn at the given time:
// they are there again. A goodbye after that stays.
func (l *leaving) back(sessionID string, typed time.Time) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// A turn's time is cut to a millisecond.
	if !l.said[sessionID].Truncate(time.Millisecond).After(typed) {
		delete(l.said, sessionID)
		delete(l.unseen, sessionID)
	}
}

// look goes through the conversations in which a workflow or a monitor runs.
func (l *leaving) look(ids []string, now time.Time) {
	open := map[string]bool{}
	for _, id := range l.srv.API.Viewed() {
		open[id] = true
	}
	for _, id := range ids {
		l.mu.Lock()
		said, told := l.said[id]
		if open[id] {
			delete(l.unseen, id)
			if told && now.Sub(said) > leavingOther {
				delete(l.said, id)
			}
			l.mu.Unlock()
			continue
		}
		since, ok := l.unseen[id]
		if !ok {
			since = now
			l.unseen[id] = now
		}
		l.mu.Unlock()
		if !told && (now.Sub(since) < leavingGone || !l.interactive(id)) {
			continue
		}
		ctx := context.Background()
		if s, err := l.srv.Store.GetSession(ctx, id); err != nil || s.Background {
			continue
		}
		l.mu.Lock()
		if l.said[id] != said || l.unseen[id] != since { // the person came back
			l.mu.Unlock()
			continue
		}
		delete(l.said, id)
		delete(l.unseen, id)
		l.srv.executor.endMonitors(id, nil) // a turn that starts them anew waits in back
		l.mu.Unlock()
		l.end(ctx, id)
	}
}

// interactive reports whether the conversation is a terminal's: an API
// client's has none open at any time.
func (l *leaving) interactive(id string) bool {
	tasks, err := l.srv.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: id, Roots: true})
	if err != nil {
		return false
	}
	last := clientTask(tasks)
	return last != nil && last.Metadata[InteractiveKey] == "true"
}

// end stops the scripts and leaves a line in the conversation for who opens it again.
func (l *leaving) end(ctx context.Context, id string) {
	texts, rows := l.srv.shells.LeaveScripts(id)
	if len(texts) == 0 {
		return
	}
	slog.Info("workflows stopped: nobody has the conversation open", "session_id", id)
	if l.srv.executor.sessionBusy(ctx, id) { // its turn writes the transcript
		for i, text := range texts {
			l.srv.shells.Notify(id, text, rows[i])
		}
		return
	}
	ws, err := l.srv.executor.workspace(&core.Session{ID: id})
	if err == nil {
		tr, terr := l.srv.transcripts.Open(filepath.Join(ws, "memory", "transcript.json"))
		if err = terr; err == nil {
			tr.Append(runtime.NoticeEntry(texts, rows))
			err = tr.Save()
		}
	}
	if err != nil {
		slog.Warn("say that a workflow was stopped", "session_id", id, "err", err)
	}
}
