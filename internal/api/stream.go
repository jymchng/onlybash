package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jymchng/onlybash/internal/store"
)

var (
	sseData  = []byte("data: ")
	sseEnd   = []byte("\n\n")
	ssePing  = []byte(": ping\n\n")
	sseID    = []byte("id: ")
	sseRetry = []byte("retry: 1000\n\n")
)

// sseWriter writes Server-Sent Events frames through one buffered writer and
// one reused JSON encoder, so a delivered event costs no per-event format or
// marshal buffer (PRD-042).
type sseWriter struct {
	out io.Writer
	bw  *bufio.Writer
	enc *json.Encoder
}

func newSSEWriter(w io.Writer) *sseWriter {
	bw := bufio.NewWriterSize(w, 16<<10)
	return &sseWriter{out: w, bw: bw, enc: json.NewEncoder(bw)}
}

// open announces the reconnect delay once, as the SSE `retry` field
// (1 s), so an EventSource client reconnects promptly.
func (s *sseWriter) open() error {
	_, err := s.bw.Write(sseRetry)
	return err
}

// id writes the event's sequence as the SSE `id` field. A client echoes it
// as Last-Event-ID when it reconnects.
func (s *sseWriter) id(seq int64) error {
	if _, err := s.bw.Write(sseID); err != nil {
		return err
	}
	if _, err := s.bw.WriteString(strconv.FormatInt(seq, 10)); err != nil {
		return err
	}
	return s.bw.WriteByte('\n')
}

// event writes one frame for v: its sequence as `id`, then `data`.
func (s *sseWriter) event(seq int64, v any) error {
	if err := s.id(seq); err != nil {
		return err
	}
	return s.data(v)
}

// data writes one data frame for v (used by streams without sequences).
func (s *sseWriter) data(v any) error {
	if _, err := s.bw.Write(sseData); err != nil {
		return err
	}
	if err := s.enc.Encode(v); err != nil { // ends with a newline
		return err
	}
	return s.bw.WriteByte('\n')
}

// ping writes a keep-alive comment and flushes it.
func (s *sseWriter) ping() error {
	if _, err := s.bw.Write(ssePing); err != nil {
		return err
	}
	return s.bw.Flush()
}

func (s *sseWriter) flush() error { return s.bw.Flush() }

// ssePollInterval is how often the stream polls the store for new events.
var ssePollInterval = 250 * time.Millisecond

// ssePingInterval is the keep-alive comment interval.
var ssePingInterval = 15 * time.Second

// sseWaitInterval bounds one WaitEvents call: the wait returns at least this
// often so the same goroutine can write keep-alives and notice a terminal
// task, instead of one goroutine + channel per wait.
var sseWaitInterval = 500 * time.Millisecond

// sseTaskRefreshInterval is how often an idle wait re-reads the task to notice
// a terminal state that arrived without a matching event.
var sseTaskRefreshInterval = 2 * time.Second

// streamCursor is the sequence to resume after: the after_seq query when it
// is present (0 included), else the Last-Event-ID header an EventSource
// client sends on reconnect. An absent or invalid value means 0, the whole
// log.
func streamCursor(r *http.Request) int64 {
	if q := r.URL.Query(); q.Has("after_seq") {
		n, err := strconv.ParseInt(q.Get("after_seq"), 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		return n
	}
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		return n
	}
	return 0
}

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

	ctx := r.Context()
	sw := newSSEWriter(w)
	if err := sw.open(); err != nil {
		return
	}
	flusher.Flush()
	// Replay any events already recorded, from the caller's cursor.
	lastSeq := s.replayEvents(ctx, sw, flusher, taskID, streamCursor(r))

	if task.State.Terminal() {
		return
	}

	if notifier, ok := s.deps.Store.(store.EventNotifier); ok {
		s.streamWithNotifier(ctx, sw, flusher, taskID, lastSeq, notifier)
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
			_ = sw.ping()
			flusher.Flush()
		case <-poll.C:
			lastSeq = s.replayEvents(ctx, sw, flusher, taskID, lastSeq)
			current, err := s.deps.Store.GetTask(ctx, taskID)
			if err != nil {
				return
			}
			if current.State.Terminal() {
				// Drain any final events appended between polls.
				s.replayEvents(ctx, sw, flusher, taskID, lastSeq)
				flusher.Flush()
				return
			}
		}
	}
}

// streamWithNotifier pushes events without polling: WaitEvents blocks until
// an event is appended for the task (or the bounded wait ends). Keep-alive
// pings and the terminal check run on this same goroutine while waiting, so a
// wait costs no goroutine or channel. A terminal task state ends the stream.
func (s *Server) streamWithNotifier(ctx context.Context, sw *sseWriter, flusher http.Flusher, taskID string, lastSeq int64, notifier store.EventNotifier) {
	lastPing := time.Now()
	lastCheck := time.Now()
	for {
		if ctx.Err() != nil {
			return
		}
		waitCtx, cancel := context.WithTimeout(ctx, sseWaitInterval)
		evs, err := notifier.WaitEvents(waitCtx, taskID, lastSeq, 0)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			if time.Since(lastPing) >= ssePingInterval {
				_ = sw.ping()
				flusher.Flush()
				lastPing = time.Now()
			}
			if time.Since(lastCheck) >= sseTaskRefreshInterval {
				current, gerr := s.deps.Store.GetTask(ctx, taskID)
				if gerr != nil {
					return
				}
				if current.State.Terminal() {
					s.replayEvents(ctx, sw, flusher, taskID, lastSeq)
					flusher.Flush()
					return
				}
				lastCheck = time.Now()
			}
			continue
		}
		if err != nil {
			if errors.Is(err, store.ErrNoEventWait) {
				s.streamPollFallback(ctx, sw, flusher, taskID, lastSeq)
			}
			return
		}
		for _, ev := range evs {
			if werr := sw.event(ev.Seq, ev); werr != nil {
				return
			}
			lastSeq = ev.Seq
		}
		if len(evs) > 0 {
			_ = sw.flush()
			flusher.Flush()
			lastPing = time.Now()
		}
		current, gerr := s.deps.Store.GetTask(ctx, taskID)
		if gerr != nil {
			return
		}
		lastCheck = time.Now()
		if current.State.Terminal() {
			s.replayEvents(ctx, sw, flusher, taskID, lastSeq)
			flusher.Flush()
			return
		}
	}
}

// streamPollFallback is the legacy polling loop, used when the store cannot
// notify.
func (s *Server) streamPollFallback(ctx context.Context, sw *sseWriter, flusher http.Flusher, taskID string, lastSeq int64) {
	poll := time.NewTicker(ssePollInterval)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			lastSeq = s.replayEvents(ctx, sw, flusher, taskID, lastSeq)
			current, err := s.deps.Store.GetTask(ctx, taskID)
			if err != nil {
				return
			}
			if current.State.Terminal() {
				s.replayEvents(ctx, sw, flusher, taskID, lastSeq)
				flusher.Flush()
				return
			}
		}
	}
}

// replayEvents writes events after afterSeq and returns the new cursor.
func (s *Server) replayEvents(ctx context.Context, sw *sseWriter, flusher http.Flusher, taskID string, afterSeq int64) int64 {
	events, err := s.deps.Store.ListEvents(ctx, taskID, afterSeq, 0)
	if err != nil {
		return afterSeq
	}
	cursor := afterSeq
	for _, ev := range events {
		if err := sw.event(ev.Seq, ev); err != nil {
			return cursor
		}
		cursor = ev.Seq
	}
	if len(events) > 0 {
		_ = sw.flush()
		flusher.Flush()
	}
	return cursor
}
