package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func TestReadStreamPreservesBufferedErrorAfterEventsClose(t *testing.T) {
	t.Parallel()
	events := make(chan *core.Event)
	errs := make(chan error, 1)
	want := errors.New("connection reset by peer")
	errs <- want
	close(errs)
	close(events)
	_, err, done := readStream(&client.EventStream{Events: events, Errs: errs})
	if !done || !errors.Is(err, want) {
		t.Fatalf("readStream = (%v, %v); want terminal error %v", err, done, want)
	}
}

func TestStreamEndWithoutTerminalEventIsNotSuccess(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.running = true
	m = update(t, m, streamEndMsg{})
	if !m.running {
		t.Fatal("a dropped stream ended the turn instead of reconnecting")
	}
	// Three failed reconnects end the turn with a diagnostic, never success.
	for i := 0; i < streamReconnectAttempts; i++ {
		m = update(t, m, streamReconnectFailedMsg{err: errors.New("connection refused")})
	}
	out := m.View()
	if m.running || strings.Contains(out, "task completed") || !strings.Contains(out, "lost the connection to the daemon") {
		t.Fatalf("unconfirmed stream end rendered as success or without diagnostic: %q", out)
	}
}

func TestReadStreamDrainsEventsBeforeTerminalError(t *testing.T) {
	t.Parallel()
	events := make(chan *core.Event, 2)
	errs := make(chan error, 1)
	first := &core.Event{Type: "model.delta"}
	last := &core.Event{Type: "task.failed"}
	events <- first
	events <- last
	want := errors.New("broken stream")
	errs <- want
	close(events)
	close(errs)
	s := &client.EventStream{Events: events, Errs: errs}
	for _, wantEvent := range []*core.Event{first, last} {
		ev, err, done := readStream(s)
		if ev != wantEvent || err != nil || done {
			t.Fatalf("got %v, %v, %v", ev, err, done)
		}
	}
	_, err, done := readStream(s)
	if !done || !errors.Is(err, want) {
		t.Fatalf("got %v, %v", err, done)
	}
}

func TestTaskFailurePreservesPartialAnswerBeforeError(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.running = true
	m.answer = "Partial response"
	m = update(t, m, eventMsg{ev: &core.Event{Type: "task.failed", Data: map[string]any{"error": "provider unavailable"}}})
	out := m.View()
	if m.running || m.answer != "" || !strings.Contains(out, "Partial response") || strings.Index(out, "Partial response") > strings.Index(out, "provider unavailable") {
		t.Fatalf("failure lost or misplaced partial response: %q", out)
	}
}

func TestTaskFailureWithoutDiagnosticShowsFallback(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.running = true
	m = update(t, m, eventMsg{ev: &core.Event{Type: "task.failed"}})
	if out := m.View(); !strings.Contains(out, "The turn failed and gave no reason") {
		t.Fatal(out)
	}
}

func TestLateStreamEndDoesNotOverwriteTerminalFailure(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.running = true
	m.taskID = "tsk_current"
	m = update(t, m, eventMsg{ev: &core.Event{Type: "task.failed", Data: map[string]any{"error": "provider unavailable"}}})
	before := m.View()
	m = update(t, m, streamEndMsg{taskID: "tsk_current"})
	if out := m.View(); out != before {
		t.Fatalf("late end changed failure: %q", out)
	}
}

func TestReadStreamClosedErrorsStillReadsEvent(t *testing.T) {
	t.Parallel()
	events := make(chan *core.Event)
	errs := make(chan error)
	close(errs)
	want := &core.Event{Type: "task.failed"}
	go func() { events <- want; close(events) }()
	s := &client.EventStream{Events: events, Errs: errs}
	ev, err, done := readStream(s)
	if ev != want || err != nil || done {
		t.Fatalf("got %v, %v, %v", ev, err, done)
	}
	ev, err, done = readStream(s)
	if ev != nil || err != nil || !done {
		t.Fatalf("clean end = %v, %v, %v", ev, err, done)
	}
}

func TestReadStreamCleanClosure(t *testing.T) {
	t.Parallel()
	events := make(chan *core.Event)
	errs := make(chan error)
	close(events)
	close(errs)
	ev, err, done := readStream(&client.EventStream{Events: events, Errs: errs})
	if ev != nil || err != nil || !done {
		t.Fatalf("clean end = %v, %v, %v", ev, err, done)
	}
}
