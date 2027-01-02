package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// newJSONRequest builds a request with a JSON body (used where headers such as
// Idempotency-Key are needed).
func (c *Client) newJSONRequest(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL()+path, rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		calls.SetHeader(req.Header, "Content-Type", "application/json")
	}
	calls.SetHeader(req.Header, "Accept", "application/json")
	sayProgram(req)
	c.setTerminal(req)
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	return req, nil
}

// send executes a request and decodes the response into out.
func (c *Client) send(req *http.Request, out any) error {
	resp, err := roundTrip(c.http, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return decodeError(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(c.answer(resp.Body)).Decode(out); err != nil && err != io.EOF {
		return errs.Errorf("decode %s %s: %w", req.Method, req.URL.Path, err)
	}
	return nil
}

// Notification is a lightweight change notice from GET /v1/events/stream.
type Notification struct {
	_         [0]func()
	Type      string `json:"type"`
	TaskID    string `json:"task_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	AgentID   string `json:"agent_id,omitempty"`
	// ScheduleID names the schedule of schedule.changed (PRD-063).
	ScheduleID string `json:"schedule_id,omitempty"`
	State      string `json:"state,omitempty"`
	Seq        int64  `json:"seq,omitempty"`
	At         string `json:"at,omitempty"`
	// Others, of session.viewers, is how many other terminals show the
	// session named with StreamNotifications' "viewing".
	Others int `json:"others,omitempty"`
	// Goal, of goal.checked, has the data of the event of that name.
	Goal map[string]any `json:"goal,omitempty"`
	// By is the terminal (AsTerminal) that rewound a session, "" for another
	// client: of session.changed with the state "rewound".
	By string `json:"by,omitempty"`
}

// NotificationStream is a live stream of change notifications.
type NotificationStream struct {
	Notifications chan Notification
	Errs          chan error
	Done          chan struct{}
	Status        int // HTTP status code (200 on success, 404 when unsupported)
	resp          *http.Response
	cancel        context.CancelFunc
	// Cancel is set by the opener when it wants to be able to stop the
	// underlying context (used by Close).
	Cancel context.CancelFunc
}

// Close terminates the stream.
func (s *NotificationStream) Close() {
	if s.Cancel != nil {
		s.Cancel()
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.resp != nil {
		_ = s.resp.Body.Close()
	}
}

// StreamNotifications opens the change-notification stream
// (GET /v1/events/stream). A 404 returns a stream with Status 404 and no
// error so callers can fall back to polling older daemons.
func (c *Client) StreamNotifications(ctx context.Context, filter map[string]string) (*NotificationStream, error) {
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL()+"/v1/events/stream"+query(filter), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	calls.SetHeader(req.Header, "Accept", "text/event-stream")
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	hc := *c.http
	hc.Timeout = 0
	resp, err := roundTrip(&hc, req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		cancel()
		return &NotificationStream{
			Notifications: make(chan Notification),
			Errs:          make(chan error, 1),
			Done:          make(chan struct{}),
			Status:        http.StatusNotFound,
		}, nil
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		cancel()
		return nil, decodeError(resp)
	}
	s := &NotificationStream{
		Notifications: make(chan Notification, 32),
		Errs:          make(chan error, 1),
		Done:          make(chan struct{}),
		Status:        resp.StatusCode,
		resp:          resp,
		cancel:        cancel,
	}
	go s.pump()
	return s, nil
}

func (s *NotificationStream) pump() {
	defer close(s.Done)
	defer close(s.Notifications)
	defer close(s.Errs)
	sc := bufio.NewScanner(s.resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var n Notification
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &n); err != nil {
			s.Errs <- errs.Errorf("decode notification: %w", err)
			return
		}
		s.Notifications <- n
	}
	if err := sc.Err(); err != nil && !strings.Contains(err.Error(), "context canceled") {
		s.Errs <- err
	}
}

// EventStream is a live stream of task events.
type EventStream struct {
	// Events receives decoded events until the stream closes.
	Events chan *core.Event
	// Errs receives at most one error, then closes.
	Errs chan error
	// Done closes when the stream ends.
	Done chan struct{}

	resp   *http.Response
	cancel context.CancelFunc
	// lastSeq is the sequence of the last stored event delivered, so a
	// caller can resume after it.
	lastSeq atomic.Int64
}

// LastSeq is the sequence of the last stored event delivered on this stream;
// 0 before any. It is safe to read while the stream is live.
func (s *EventStream) LastSeq() int64 { return s.lastSeq.Load() }

// Close terminates the stream.
func (s *EventStream) Close() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.resp != nil {
		_ = s.resp.Body.Close()
	}
}

// StreamEvents opens the SSE stream for a task. The caller must Close the
// stream; Events and Errs are closed when the stream ends.
func (c *Client) StreamEvents(ctx context.Context, taskID string) (*EventStream, error) {
	return c.StreamEventsFrom(ctx, taskID, 0)
}

// StreamEventsFrom opens the SSE stream for a task, after afterSeq: the
// server sends only events with a greater sequence. afterSeq 0 reads from the
// start.
func (c *Client) StreamEventsFrom(ctx context.Context, taskID string, afterSeq int64) (*EventStream, error) {
	ctx, cancel := context.WithCancel(ctx)
	path := "/v1/tasks/" + taskID + "/events/stream"
	if afterSeq > 0 {
		path += "?after_seq=" + strconv.FormatInt(afterSeq, 10)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL()+path, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	calls.SetHeader(req.Header, "Accept", "text/event-stream")
	if afterSeq > 0 {
		// EventSource clients send this on reconnect; the server reads it
		// when after_seq is absent. Sending both keeps proxies honest.
		calls.SetHeader(req.Header, "Last-Event-ID", strconv.FormatInt(afterSeq, 10))
	}
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	// SSE connections are long-lived; use a client without the JSON timeout.
	hc := *c.http
	hc.Timeout = 0
	resp, err := roundTrip(&hc, req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		cancel()
		if resp.StatusCode == http.StatusNotFound && c.recover != nil {
			return nil, &GoneError{errLost}
		}
		return nil, decodeError(resp)
	}

	s := &EventStream{
		Events: make(chan *core.Event, 16),
		Errs:   make(chan error, 1),
		Done:   make(chan struct{}),
		resp:   resp,
		cancel: cancel,
	}
	go s.pump()
	return s, nil
}

func (s *EventStream) pump() {
	defer close(s.Done)
	defer close(s.Events)
	defer close(s.Errs)
	sc := bufio.NewScanner(s.resp.Body)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	var wireID int64
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "id: ") {
			if n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "id: ")), 10, 64); err == nil {
				wireID = n
			}
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		var ev core.Event
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			s.Errs <- errs.Errorf("decode event: %w", err)
			return
		}
		if ev.Seq == 0 {
			ev.Seq = wireID // an older frame: the SSE id is the sequence
		}
		// events.gap carries the oldest retained sequence but is not itself
		// stored: resuming after it would skip that oldest event.
		if ev.Seq > 0 && ev.Type != "events.gap" {
			s.lastSeq.Store(ev.Seq)
		}
		debugf("events", "%s", payload)
		s.Events <- &ev
	}
	if err := sc.Err(); err != nil && !strings.Contains(err.Error(), "context canceled") {
		s.Errs <- err
	}
}

// Retry pacing for FollowEvents: 250 ms doubling to 2 s, retried for at most
// followRetryWindow after the first failure. Variables so tests can shorten
// them.
var (
	followRetryBase   = 250 * time.Millisecond
	followRetryMax    = 2 * time.Second
	followRetryWindow = 30 * time.Second
)

// FollowEvents consumes the SSE stream of a task until a terminal event or
// ctx ends, reconnecting after a dropped connection with capped backoff from
// the last sequence seen. onEvent (may be nil) sees every event once, in
// order.
//
// It returns the task's error if the task failed, nil after a completed or
// cancelled task, and the last connection error when ctx is still live but
// reconnection has exhausted its retry window.
func (c *Client) FollowEvents(ctx context.Context, taskID string, afterSeq int64, onEvent func(*core.Event)) error {
	cursor := afterSeq
	backoff := followRetryBase
	var windowEnd time.Time
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		stream, err := c.StreamEventsFrom(ctx, taskID, cursor)
		if err == nil {
			out := consumeEvents(stream, &cursor, onEvent)
			stream.Close()
			if out.terminal {
				return out.err
			}
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			if out.delivered > 0 {
				// The connection carried events: the next drop starts a
				// fresh retry window and backoff.
				windowEnd = time.Time{}
				backoff = followRetryBase
			}
			err = out.err
		} else if errors.Is(err, errLost) {
			return err
		}
		if windowEnd.IsZero() {
			windowEnd = time.Now().Add(followRetryWindow)
		}
		if !time.Now().Before(windowEnd) {
			return err
		}
		if werr := sleepContext(ctx, backoff); werr != nil {
			return werr
		}
		if backoff *= 2; backoff > followRetryMax {
			backoff = followRetryMax
		}
	}
}

// streamOutcome is how one connection ended.
type streamOutcome struct {
	// terminal is set when a terminal task event was delivered.
	terminal bool
	// delivered is how many events reached onEvent.
	delivered int
	// err is the task's error (terminal) or the connection's.
	err error
}

// consumeEvents reads one stream to its end, advancing cursor over stored
// events and delivering each event at most once.
func consumeEvents(s *EventStream, cursor *int64, onEvent func(*core.Event)) streamOutcome {
	delivered := 0
	for {
		ev, err, done := nextEvent(s)
		if done {
			if err != nil {
				return streamOutcome{err: err, delivered: delivered}
			}
			return streamOutcome{err: errs.Errorf("event stream for task closed before a terminal event"), delivered: delivered}
		}
		if ev.Type != "events.gap" {
			if ev.Seq != 0 && ev.Seq <= *cursor {
				continue // already delivered: a replay after a reconnect
			}
			if ev.Seq > *cursor {
				*cursor = ev.Seq
			}
		}
		if onEvent != nil {
			onEvent(ev)
		}
		delivered++
		switch ev.Type {
		case "task.completed", "task.cancelled":
			return streamOutcome{terminal: true, delivered: delivered}
		case "task.failed":
			msg, _ := ev.Data["error"].(string)
			if msg == "" {
				msg = "task failed"
			}
			return streamOutcome{terminal: true, delivered: delivered, err: errors.New(msg)}
		}
	}
}

// nextEvent reads the next event, preferring buffered events over the error
// channel (both close together at end of stream).
func nextEvent(s *EventStream) (*core.Event, error, bool) {
	events, errs := s.Events, s.Errs
	for events != nil || errs != nil {
		select {
		case ev, ok := <-events:
			if ok {
				return ev, nil, false
			}
			events = nil
		default:
		}
		if events == nil && errs == nil {
			break
		}
		select {
		case ev, ok := <-events:
			if ok {
				return ev, nil, false
			}
			events = nil
		case err, ok := <-errs:
			if ok && err != nil {
				return nil, err, true
			}
			errs = nil
		}
	}
	return nil, nil, true
}

// sleepContext waits for d or ctx, whichever comes first.
func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
