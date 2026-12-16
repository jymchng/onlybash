package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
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
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

// send executes a request and decodes the response into out.
func (c *Client) send(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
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
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil && err != io.EOF {
		return fmt.Errorf("decode %s %s: %w", req.Method, req.URL.Path, err)
	}
	return nil
}

// Notification is a lightweight change notice from GET /v1/events/stream.
type Notification struct {
	Type      string `json:"type"`
	TaskID    string `json:"task_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	AgentID   string `json:"agent_id,omitempty"`
	State     string `json:"state,omitempty"`
	Seq       int64  `json:"seq,omitempty"`
	At        string `json:"at,omitempty"`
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
	req, err := http.NewRequestWithContext(ctx, "GET", c.base+"/v1/events/stream"+query(filter), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	hc := *c.http
	hc.Timeout = 0
	resp, err := hc.Do(req)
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
			s.Errs <- fmt.Errorf("decode notification: %w", err)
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
}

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
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, "GET", c.base+"/v1/tasks/"+taskID+"/events/stream", nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	// SSE connections are long-lived; use a client without the JSON timeout.
	hc := *c.http
	hc.Timeout = 0
	resp, err := hc.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		cancel()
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
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		var ev core.Event
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			s.Errs <- fmt.Errorf("decode event: %w", err)
			return
		}
		debugf("events", "%s", payload)
		s.Events <- &ev
	}
	if err := sc.Err(); err != nil && !strings.Contains(err.Error(), "context canceled") {
		s.Errs <- err
	}
}
