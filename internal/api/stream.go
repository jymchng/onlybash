package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// ssePollInterval is how often the stream polls the store for new events.
var ssePollInterval = 250 * time.Millisecond

// ssePingInterval is the keep-alive comment interval.
var ssePingInterval = 15 * time.Second

// streamTaskEvents streams task events as Server-Sent Events.
func (s *Server) streamTaskEvents(w http.ResponseWriter, r *http.Request) {
	taskID := pathID(r, "task_id")
	task, err := s.deps.Store.GetTask(r.Context(), taskID)
	if err != nil {
		respondError(w, r, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		respondError(w, r, errBadRequest("streaming unsupported by this server"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ctx := r.Context()
	var lastSeq int64
	// Replay any events already recorded.
	lastSeq = s.replayEvents(ctx, w, flusher, taskID, lastSeq)

	if task.State.Terminal() {
		return
	}

	if notifier, ok := s.deps.Store.(store.EventNotifier); ok {
		s.streamWithNotifier(ctx, w, flusher, taskID, lastSeq, notifier)
		return
	}
	poll := time.NewTicker(ssePollInterval)
	defer poll.Stop()
	ping := time.NewTicker(ssePingInterval)
	defer ping.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-poll.C:
			lastSeq = s.replayEvents(ctx, w, flusher, taskID, lastSeq)
			current, err := s.deps.Store.GetTask(ctx, taskID)
			if err != nil {
				return
			}
			if current.State.Terminal() {
				// Drain any final events appended between polls.
				s.replayEvents(ctx, w, flusher, taskID, lastSeq)
				flusher.Flush()
				return
			}
		}
	}
}

// streamWithNotifier pushes events without polling: WaitEvents blocks until
// an event is appended for the task (or ctx ends). Keep-alive pings are
// written by the same goroutine while waiting. A terminal task state ends
// the stream.
func (s *Server) streamWithNotifier(ctx context.Context, w http.ResponseWriter, flusher http.Flusher, taskID string, lastSeq int64, notifier store.EventNotifier) {
	ping := time.NewTicker(ssePingInterval)
	defer ping.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		type waitResult struct {
			evs []*core.Event
			err error
		}
		waitCtx, cancel := context.WithCancel(ctx)
		done := make(chan waitResult, 1)
		go func() {
			evs, err := notifier.WaitEvents(waitCtx, taskID, lastSeq, 0)
			done <- waitResult{evs: evs, err: err}
		}()
		var res waitResult
		waiting := true
		for waiting {
			select {
			case <-ctx.Done():
				cancel()
				return
			case <-ping.C:
				fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			case res = <-done:
				waiting = false
			}
		}
		cancel()
		if res.err != nil {
			if errors.Is(res.err, store.ErrNoEventWait) {
				s.streamPollFallback(ctx, w, flusher, taskID, lastSeq)
			}
			return
		}
		for _, ev := range res.evs {
			b, merr := json.Marshal(ev)
			if merr != nil {
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", b)
			lastSeq = ev.Seq
		}
		if len(res.evs) > 0 {
			flusher.Flush()
		}
		current, err := s.deps.Store.GetTask(ctx, taskID)
		if err != nil {
			return
		}
		if current.State.Terminal() {
			s.replayEvents(ctx, w, flusher, taskID, lastSeq)
			flusher.Flush()
			return
		}
	}
}

// streamPollFallback is the legacy polling loop, used when the store cannot
// notify.
func (s *Server) streamPollFallback(ctx context.Context, w http.ResponseWriter, flusher http.Flusher, taskID string, lastSeq int64) {
	poll := time.NewTicker(ssePollInterval)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			lastSeq = s.replayEvents(ctx, w, flusher, taskID, lastSeq)
			current, err := s.deps.Store.GetTask(ctx, taskID)
			if err != nil {
				return
			}
			if current.State.Terminal() {
				s.replayEvents(ctx, w, flusher, taskID, lastSeq)
				flusher.Flush()
				return
			}
		}
	}
}

// replayEvents writes events after afterSeq and returns the new cursor.
func (s *Server) replayEvents(ctx context.Context, w http.ResponseWriter, flusher http.Flusher, taskID string, afterSeq int64) int64 {
	events, err := s.deps.Store.ListEvents(ctx, taskID, afterSeq, 0)
	if err != nil {
		return afterSeq
	}
	cursor := afterSeq
	for _, ev := range events {
		b, merr := json.Marshal(ev)
		if merr != nil {
			continue
		}
		fmt.Fprintf(w, "data: %s\n\n", b)
		cursor = ev.Seq
	}
	if len(events) > 0 {
		flusher.Flush()
	}
	return cursor
}
