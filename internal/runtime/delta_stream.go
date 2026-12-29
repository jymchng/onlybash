package runtime

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// deltaFlushBytes and deltaFlushEvery bound how text streamed by the
// provider is batched into model.delta events: a batch is emitted once it
// holds this many bytes, or this long after its first byte, so clients see
// text as it is generated without one stored event per token. The first words
// of an answer do not wait; the batch after them waits twice as long, so that
// makes one more event at most, and mostly none.
const (
	deltaFlushBytes = 96
	deltaFlushEvery = 30 * time.Millisecond
)

// deltaStream turns one model call's streamed text into model.delta events
// (PRD-005). Provider callbacks and the flush timer may run on different
// goroutines; everything is under mu.
type deltaStream struct {
	e    *EngineImpl
	cfg  *Config
	turn int

	mu    sync.Mutex
	buf   strings.Builder // received, not yet emitted
	sent  strings.Builder // emitted for the current attempt
	best  string          // the longest text of an attempt that was withdrawn
	timer *time.Timer
	// begun: the first text of the attempt was emitted; second: the next batch
	// is the one after it.
	begun, second bool

	display *messageDisplay // nil without MessageDisplay hooks
}

func newDeltaStream(ctx context.Context, e *EngineImpl, cfg *Config, turn int) *deltaStream {
	d := &deltaStream{e: e, cfg: cfg, turn: turn}
	d.display = e.newMessageDisplay(ctx, d)
	return d
}

// handler is what the provider calls as text arrives.
func (d *deltaStream) handler() model.StreamHandler {
	return model.StreamHandler{Text: d.text, Restart: d.restart}
}

func (d *deltaStream) text(s string) {
	if s == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.display != nil {
		d.display.textLocked(s)
		return
	}
	d.buf.WriteString(s)
	first := !d.begun && strings.TrimSpace(s) != ""
	if first || d.buf.Len() >= deltaFlushBytes {
		d.begun = d.begun || first
		d.flushLocked()
		d.second = first
		return
	}
	if d.timer == nil {
		wait := deltaFlushEvery
		if d.second {
			wait, d.second = 2*deltaFlushEvery, false
		}
		d.timer = time.AfterFunc(wait, func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.timer = nil
			d.flushLocked()
		})
	}
}

func (d *deltaStream) flushLocked() {
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	if d.buf.Len() == 0 {
		return
	}
	s := d.buf.String()
	d.buf.Reset()
	d.sent.WriteString(s)
	d.e.emit(d.cfg, "model.delta", map[string]any{"text": s, "turn": d.turn})
}

// flush emits pending text now.
func (d *deltaStream) flush() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.flushLocked()
}

// restart withdraws the text of an attempt that failed (the provider sends
// the request again, or the runtime retries or falls back to another
// model): pending text is dropped and, when some was already emitted,
// model.restart tells clients to discard this call's streamed text.
func (d *deltaStream) restart() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.restartLocked()
}

func (d *deltaStream) restartLocked() {
	if d.display != nil {
		if len(d.display.got) > len(d.best) {
			d.best = d.display.got
		}
		d.display.forgetLocked()
	}
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	if n := d.sent.Len() + d.buf.Len(); n > len(d.best) {
		d.best = d.sent.String() + d.buf.String()
	}
	d.buf.Reset()
	d.begun, d.second = false, false
	if d.sent.Len() > 0 {
		d.sent.Reset()
		d.e.emit(d.cfg, "model.restart", map[string]any{"turn": d.turn})
	}
}

// kept is what is left of an answer when no attempt brought it to its end:
// the text on the screen, or an earlier attempt's that said more, which is
// emitted again.
func (d *deltaStream) kept() string {
	if d.display != nil {
		d.mu.Lock()
		text := d.display.got
		if len(d.best) > len(text) {
			text = d.best
		}
		d.mu.Unlock()
		d.display.finish(text)
		return text
	}
	d.flush()
	d.mu.Lock()
	defer d.mu.Unlock()
	if best := d.best; len(best) > d.sent.Len() {
		if d.sent.Len() > 0 {
			d.sent.Reset()
			d.e.emit(d.cfg, "model.restart", map[string]any{"turn": d.turn})
		}
		d.buf.WriteString(best)
		d.flushLocked()
	}
	return d.sent.String()
}

// finish emits what is still pending and reconciles the stream with the
// call's final text: nothing more when they match, the missing tail when
// the stream was a prefix, and otherwise a restart and the whole text (a
// provider that did not stream gets its text in 96-byte events, as before).
func (d *deltaStream) finish(final string) {
	if d.display != nil {
		d.display.finish(final)
		return
	}
	d.mu.Lock()
	d.flushLocked()
	sent := d.sent.String()
	d.mu.Unlock()
	switch {
	case sent == final:
	case strings.HasPrefix(final, sent):
		d.e.emitDeltas(d.cfg, final[len(sent):], d.turn)
	default:
		d.restart()
		d.e.emitDeltas(d.cfg, final, d.turn)
	}
}
