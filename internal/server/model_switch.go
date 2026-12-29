package server

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The hooks around a change of a conversation's model, and Interrupt's, after
// Claude Code's documentation.

// switchNoteWait is how long a request waits for what PostModelSwitch hooks
// have to say; later it goes with the next one.
const switchNoteWait = 5 * time.Second

// switchNote is what the hooks said after the last change of a model.
type switchNote struct {
	done  chan struct{} // closed when texts is there
	texts []string
}

// modelSwitchRequest is the hooks' input for a switch. nil: no hook concerns it.
func (e *Executor) modelSwitchRequest(ctx context.Context, event string, session *core.Session, sw api.ModelSwitch) (runtime.HookRunner, hooks.Request) {
	last := newestTopLevelTask(ctx, e.srv.Store, session.ID)
	run, req, err := e.sessionHooks(ctx, session, last)
	if err != nil {
		slog.Warn("the hooks of a model switch", "session_id", session.ID, "err", err)
	}
	kind := ""
	if family, _ := model.ClaudeVersion(sw.To); family != "" {
		kind = model.CanonicalName(sw.To)
	}
	if err != nil || run == nil || !run.Matches(event, kind, nil) {
		return nil, hooks.Request{}
	}
	r := req(event)
	r.Kind = kind
	ttl, life := "5m", 5*time.Minute
	if _, t := config.PromptCachePolicy(taskFlag(last)); t == "1h" || t == "24h" {
		ttl, life = "1h", time.Hour
	}
	var used core.Event // the last answer
	events, _ := e.srv.Store.ListEvents(ctx, last.ID, 0, 0)
	for _, ev := range events {
		if ev.Type == "context.usage" {
			used = *ev
		}
	}
	number := func(key string) float64 {
		switch n := used.Data[key].(type) {
		case int:
			return float64(n)
		case int64:
			return float64(n)
		case float64:
			return n
		}
		return 0
	}
	tokens := number("context_tokens")
	price, pricing := model.Pricing{InputPerMTok: 5}, "default"
	if st, err := config.LoadSettings(taskFlag(last)); err == nil {
		if p, ok := st.PricingFor(sw.Provider, sw.To); ok && p.InputPerMTok > 0 {
			price, pricing = p.At(time.Now()), "catalog"
			if own, ok := config.BuiltinSettings().PricingFor(sw.Provider, sw.To); !ok || own.InputPerMTok != p.InputPerMTok {
				pricing = "configured"
			}
		}
	}
	rate := price.CacheWriteRate()
	if life == time.Hour {
		rate = price.CacheWriteHourRate()
	}
	r.Model = sw.From
	if event == hooks.PostModelSwitch {
		r.Model = sw.To
	}
	r.More = map[string]any{"from_model": sw.From, "to_model": sw.To, "requested_model": nil, "source": sw.Source,
		"context_tokens": int64(tokens), "cache_ttl": ttl, "estimated_cache_write_usd": tokens / 1e6 * rate, "pricing": pricing,
		"prompt_cache_warm": number("cache_read_tokens")+number("cache_write_tokens") > 0 && time.Since(used.At) < life}
	if sw.Requested != "" {
		r.More["requested_model"] = sw.Requested
	}
	return run, r
}

// BeforeModelSwitch runs the PreModelSwitch hooks. A switch they ask about, or
// the client unless they allow it, is refused until the person has confirmed it.
func (e *Executor) BeforeModelSwitch(ctx context.Context, session *core.Session, sw api.ModelSwitch) (res api.ModelSwitchAnswer) {
	key := session.ID + "\x00" + sw.To
	e.mu.Lock()
	asked := e.askedSwitch[key]
	delete(e.askedSwitch, key)
	e.mu.Unlock()
	if asked && sw.Confirmed {
		return res // they were heard about this one
	}
	run, req := e.modelSwitchRequest(ctx, hooks.PreModelSwitch, session, sw)
	var out hooks.Outcome
	if run != nil {
		out = run.Run(ctx, req, hookMessages(&res.Messages))
	}
	if out.Decision == hooks.None && sw.Question != "" && !sw.Confirmed {
		out = hooks.Outcome{Decision: hooks.Ask, Reason: sw.Question}
	}
	switch out.Decision {
	case hooks.Block:
		res.Refused, res.Reason = true, out.Reason
	case hooks.Ask:
		res.Refused, res.Ask, res.Reason = true, true, out.Reason
		e.mu.Lock()
		if e.askedSwitch == nil {
			e.askedSwitch = map[string]bool{}
		}
		e.askedSwitch[key] = true
		e.mu.Unlock()
	}
	return res
}

// AfterModelSwitch starts the PostModelSwitch hooks. What they say goes to the
// model with the next request.
func (e *Executor) AfterModelSwitch(ctx context.Context, session *core.Session, sw api.ModelSwitch) {
	ctx = context.WithoutCancel(ctx)
	e.mu.Lock()
	delete(e.switchNotes, session.ID) // only the last switch counts
	e.mu.Unlock()
	run, req := e.modelSwitchRequest(ctx, hooks.PostModelSwitch, session, sw)
	b, ok := run.(interface{ Background(func(context.Context)) })
	if !ok {
		return
	}
	note := &switchNote{done: make(chan struct{})}
	e.mu.Lock()
	if e.switchNotes == nil {
		e.switchNotes = map[string]*switchNote{}
	}
	e.switchNotes[session.ID] = note
	e.mu.Unlock()
	b.Background(func(ctx context.Context) {
		var said []string
		note.texts = run.Run(ctx, req, hookMessages(&said)).Context
		close(note.done)
		for _, m := range said {
			slog.Warn(m, "session_id", session.ID)
		}
	})
}

// switchTexts takes what the hooks of the session's last model switch said,
// and waits a little for it.
func (e *Executor) switchTexts(ctx context.Context, session string) []string {
	e.mu.Lock()
	note := e.switchNotes[session]
	e.mu.Unlock()
	if note == nil {
		return nil
	}
	select {
	case <-note.done:
	case <-ctx.Done():
		return nil
	case <-time.After(switchNoteWait):
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.switchNotes[session] != note {
		return nil
	}
	delete(e.switchNotes, session)
	return note.texts
}

// Interrupted notes how a turn is about to be stopped, for its Interrupt hooks.
func (e *Executor) Interrupted(taskID string, by api.InterruptedBy) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, running := e.inflight[taskID]; !running {
		return
	}
	if e.interrupts == nil {
		e.interrupts = map[string]api.InterruptedBy{}
	}
	e.interrupts[taskID] = by
}

// interruptHooks starts the Interrupt hooks of a turn that somebody stopped.
// stopped is false for one that came to its end all the same.
func (e *Executor) interruptHooks(ctx context.Context, task *core.Task, session *core.Session, stopped bool) {
	e.mu.Lock()
	by, ok := e.interrupts[task.ID]
	delete(e.interrupts, task.ID)
	e.mu.Unlock()
	if !ok || !stopped || task.ParentTaskID != "" {
		return
	}
	ctx = context.WithoutCancel(ctx)
	run, req, err := e.sessionHooks(ctx, session, task)
	if err != nil {
		slog.Warn("the Interrupt hooks", "session_id", session.ID, "err", err)
		return
	}
	b, ok := run.(interface{ Background(func(context.Context)) })
	if !ok || !run.Matches(hooks.Interrupt, "user", nil) {
		return
	}
	r := req(hooks.Interrupt)
	r.Kind, r.Reason, r.More = "user", by.Reason, map[string]any{"via": by.Via}
	b.Background(func(ctx context.Context) {
		var said []string
		run.Run(ctx, r, hookMessages(&said))
		if len(said) > 0 {
			slog.Warn(strings.Join(said, "\n"), "session_id", session.ID)
		}
	})
}
