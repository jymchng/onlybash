package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// streamReconnectAttempts is how many failed reconnects end the turn.
const streamReconnectAttempts = 3

// streamRetryDelay is the backoff before reconnect attempt n (1-based):
// 250 ms doubling, capped at 2 s.
func streamRetryDelay(attempt int) time.Duration {
	d := 250 * time.Millisecond
	for i := 1; i < attempt && d < 2*time.Second; i++ {
		d *= 2
	}
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

// reconnectOrFinish resumes a dropped turn's event stream from the last
// sequence rendered, or ends the turn after streamReconnectAttempts failed
// reconnects (as a dropped stream used to end it).
func (m *model) reconnectOrFinish(cause error) (*model, tea.Cmd) {
	if m.host() != "" && (cause == nil || client.Unanswered(cause)) {
		m.reconnects++
		m.showHostWait(cause, waitTurn)
		return m, m.reconnectStream()
	}
	if m.reconnects >= streamReconnectAttempts {
		err := cause
		if err == nil {
			err = errs.Errorf("event stream closed before task completion")
		}
		var gone *client.GoneError
		if !errors.As(err, &gone) { // that one says it all
			err = errs.Errorf("event stream disconnected: %w; the task may still be running — reattach to check its status", err)
		}
		m.clearReconnect()
		m.finishTurn(nil, nil, err)
		m.pauseGoalAfterFailure(err.Error())
		return m, nil
	}
	m.reconnects++
	m.showReconnecting()
	return m, m.reconnectStream()
}

// reconnectStream reopens the task's event stream after the last sequence
// rendered. It is a Bubble Tea command, so the wait and the request never
// block the UI goroutine.
func (m *model) reconnectStream() tea.Cmd {
	c := m.opts.Client
	taskID := m.taskID
	afterSeq := m.streamSeq
	pause := streamRetryDelay(m.reconnects)
	if m.host() != "" {
		pause = hostRetryPause(m.reconnects)
	}
	return func() tea.Msg {
		time.Sleep(pause)
		ctx, cancel := context.WithCancel(context.Background())
		s, err := c.StreamEventsFrom(ctx, taskID, afterSeq)
		if err != nil {
			cancel()
			return streamReconnectFailedMsg{err: err, taskID: taskID}
		}
		return streamOpenedMsg{stream: s, cancel: cancel, taskID: taskID}
	}
}

// showReconnecting keeps one transcript row saying the stream is being
// resumed, updating it in place across attempts.
func (m *model) showReconnecting() {
	m.showReconnectRow(m.styles.dim.Render(fmt.Sprintf("Reconnecting… · attempt %d/%d", m.reconnects, streamReconnectAttempts)) + "\n\n")
}

// showReconnectRow puts row in the place of the one before.
func (m *model) showReconnectRow(row string) {
	if m.reconnectRow >= 0 && m.reconnectRow < len(m.history) {
		m.history[m.reconnectRow] = row
		return
	}
	m.history = append(m.history, row)
	m.reconnectRow = len(m.history) - 1
}

// clearReconnect removes the "Reconnecting…" row, if any.
func (m *model) clearReconnect() {
	if m.reconnectRow >= 0 && m.reconnectRow < len(m.history) {
		m.history = append(m.history[:m.reconnectRow], m.history[m.reconnectRow+1:]...)
	}
	m.reconnectRow = -1
}

// followStream follows a task's event stream across dropped connections
// (client.FollowEvents) and exposes it through the same channels as one
// EventStream, so the print-mode loops keep their shape. The returned stop
// function ends the follow; Close on the stream itself is a no-op.
func followStream(ctx context.Context, c *client.Client, taskID string) (*client.EventStream, context.CancelFunc) {
	ctx, stop := context.WithCancel(ctx)
	s := &client.EventStream{
		Events: make(chan *core.Event, 16),
		Errs:   make(chan error, 1),
		Done:   make(chan struct{}),
	}
	go func() {
		defer close(s.Done)
		defer close(s.Events)
		defer close(s.Errs)
		err := c.FollowEvents(ctx, taskID, 0, func(ev *core.Event) {
			select {
			case s.Events <- ev:
			case <-ctx.Done():
			}
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			s.Errs <- err
		}
	}()
	return s, stop
}
