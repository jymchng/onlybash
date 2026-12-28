package server

// Questions beside a conversation that nobody typed: a suggested next prompt,
// and a recap for someone who comes back (runtime.Aside). They cost money, so
// each is asked only at the end of a request the provider still has.

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// endedMost is how many conversations keep their last request.
const endedMost = 16

// endedTurn is how a conversation's last turn ended.
type endedTurn struct {
	*runtime.Ended
	provider     model.Provider
	providerName string
	conversation string
	betas        string
	recapped     bool
	forget       *time.Timer // it holds the request too: stop it when the entry goes
}

// endedTurns has them by session. An entry goes when the provider forgets the
// request, or the next turn starts.
type endedTurns struct {
	mu sync.Mutex
	by map[string]*endedTurn
}

func (t *endedTurns) put(session string, e *endedTurn, life time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.by == nil {
		t.by = map[string]*endedTurn{}
	}
	t.remove(session)
	t.by[session] = e
	if len(t.by) > endedMost {
		oldest := ""
		for id, o := range t.by {
			if oldest == "" || o.At.Before(t.by[oldest].At) {
				oldest = id
			}
		}
		t.remove(oldest)
	}
	e.forget = time.AfterFunc(life, func() { t.drop(session, e) })
}

// drop forgets e, or whatever the session has when e is nil.
func (t *endedTurns) drop(session string, e *endedTurn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e == nil || t.by[session] == e {
		t.remove(session)
	}
}

// remove needs t.mu.
func (t *endedTurns) remove(session string) {
	if e := t.by[session]; e != nil {
		if e.forget != nil {
			e.forget.Stop()
		}
		delete(t.by, session)
	}
}

func (t *endedTurns) get(session string) *endedTurn {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.by[session]
}

// recap reports whether e may be recapped, which it may once.
func (t *endedTurns) recap(e *endedTurn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := e.recapped
	e.recapped = true
	return !was
}

// keepEnded has a run of the client's keep its last request, when the client
// asked for it.
func (s *Server) keepEnded(cfg *runtime.Config, task *core.Task, session *core.Session, provider model.Provider, name, conversation string) {
	s.ended.drop(session.ID, nil)
	if task.Metadata[core.MetaAside] != "true" {
		return
	}
	cfg.Ended = func(r *runtime.Ended) {
		s.ended.put(session.ID, &endedTurn{Ended: r, provider: provider, providerName: name, conversation: conversation, betas: task.Metadata[betasKey]},
			time.Until(r.At.Add(runtime.CacheLife(r.Request.Cache.TTL))))
	}
}

// Aside answers POST /v1/sessions/{id}/aside. Only a call that was made has a
// cost; Skipped says why there was none.
func (e *Executor) Aside(ctx context.Context, sessionID string, kind runtime.AsideKind) (*api.AsideResult, error) {
	s := e.srv
	last := s.ended.get(sessionID)
	switch {
	case last == nil || !last.Warm(core.Now()):
		return &api.AsideResult{Skipped: "cold"}, nil
	case kind == runtime.AsideSuggestion && (last.Request.Cache.Disabled || last.Cached == 0):
		return &api.AsideResult{Skipped: "cold"}, nil // the provider would read it all again
	case kind == runtime.AsideSuggestion && last.Plan:
		return &api.AsideResult{Skipped: "plan"}, nil
	}
	turns, err := e.typedTurns(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if need := map[runtime.AsideKind]int{runtime.AsideSuggestion: 2, runtime.AsideRecap: 3}[kind]; turns < need {
		return &api.AsideResult{Skipped: "short"}, nil
	}
	session, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	ws, err := e.workspace(session)
	if err != nil {
		return nil, err
	}
	tr, err := s.transcripts.Open(filepath.Join(ws, "memory", "transcript.json"))
	if err != nil {
		return nil, err
	}
	if tr.Len() != last.Entries {
		return &api.AsideResult{Skipped: "changed"}, nil
	}
	if kind == runtime.AsideRecap && !s.ended.recap(last) {
		return &api.AsideResult{Skipped: "again"}, nil
	}
	complete, cost := s.pricedCall(ctx, last.provider, last.providerName, last.Request.Model, sessionID)
	text, err := runtime.Aside(model.WithBetas(model.WithSessionID(ctx, last.conversation), last.betas), complete, last.Ended, kind)
	if err != nil {
		return nil, err
	}
	return &api.AsideResult{Text: text, CostUSD: cost()}, nil
}

// typedTurns counts the prompts of a conversation that were answered.
func (e *Executor) typedTurns(ctx context.Context, sessionID string) (int, error) {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	n := 0
	for _, t := range tasks {
		if t.State == core.TaskCompleted && !core.IsWakeInput(t.Input) {
			n++
		}
	}
	return n, err
}
