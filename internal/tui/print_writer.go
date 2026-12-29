package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// drainWait is how long a run that was stopped waits for a reader that has
// stopped reading.
const drainWait = 5 * time.Second

var errUnread = errors.New("nobody reads the output")

// lineWriter writes the lines of a run that a program reads: each whole, one
// at a time. A slow reader holds the run up; one that never reads again does
// so only until the run is stopped.
type lineWriter struct {
	out  io.Writer
	turn chan struct{}           // held by who writes
	host *hostControl            // of stream-json input
	lost error                   // with turn: why nothing more can be written
	stop context.CancelCauseFunc // ends the run when nobody can read it
}

// lineOut is the writer of the run's lines.
func (o *Options) lineOut() *lineWriter {
	if o.lines == nil {
		o.lines = &lineWriter{out: termtext.Terminal(o.Out), turn: make(chan struct{}, 1)}
	}
	return o.lines
}

func (w *lineWriter) write(ctx context.Context, line map[string]any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(line); err != nil {
		return err
	}
	w.turn <- struct{}{}
	defer func() { <-w.turn }()
	if w.lost != nil {
		return w.lost
	}
	done := make(chan error, 1)
	go func() {
		_, err := w.out.Write(b.Bytes())
		done <- err
	}()
	select {
	case w.lost = <-done:
		return w.lost
	case <-ctx.Done():
	}
	select {
	case w.lost = <-done:
	case <-time.After(drainWait):
		w.lost = errUnread
	}
	return w.lost
}

// notSent writes the result of a message that started no turn, and returns
// what the run ends with. With text output that is why itself.
func notSent(ctx context.Context, o *Options, subtype string, why error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if o.OutputFormat != "json" && o.OutputFormat != "stream-json" {
		return why
	}
	if err := o.lineOut().write(ctx, failedLine(subtype, why.Error(), o.SessionID)); err != nil {
		return err
	}
	return ErrPrintFailed
}

// failedLine is the result of something that failed before a turn began.
func failedLine(subtype, why, sessionID string) map[string]any {
	line := resultLine(subtype, why, sessionID, nil)
	line["errors"] = []string{why}
	return line
}

// untilUnread is ctx for a run that ends when its lines cannot be written.
func (o *Options) untilUnread(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := context.WithCancelCause(ctx)
	o.lineOut().stop = stop
	return ctx, func() { stop(nil) }
}

// watchOutput ends the run also while a command runs: then no line is written
// and no write would fail.
func watchOutput(ctx context.Context, o *Options) {
	if f, ok := termtext.File(o.Out); ok && !isTTY(f) {
		go func() {
			if readerLeft(ctx, f) {
				o.lineOut().stop(&lostOutput{errReaderLeft})
			}
		}()
	}
}

// errReaderLeft counts as a write that failed for the same reason.
var errReaderLeft = errs.Errorf("write: %w", brokenPipe)
