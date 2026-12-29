package runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jymchng/onlybash/internal/hooks"
)

// messageDisplay has the MessageDisplay hooks say what the person sees of an
// answer in place of its text (card #512). While it streams, the lines that
// are complete go to the hooks, and to the screen when those have answered;
// what comes meanwhile waits for the next call. With -p there is one call, with
// the whole message. The transcript and the model keep the text itself: a
// model.delta event has both.
//
// Without such a hook deltaStream has none of this, and nothing waits.
type messageDisplay struct {
	d     *deltaStream // whose mu guards the rest
	ctx   context.Context
	whole bool // one call for the message
	show  func(ctx context.Context, more map[string]any) *string

	buf   strings.Builder
	got   string // the message so far: buf's text while it streams
	at    int    // how much of it is on the screen
	id    string
	index int
	try   int                // counts the attempts: an answer about an earlier one is dropped
	stop  context.CancelFunc // of the call that runs
	busy  chan struct{}      // closed when nothing runs any more; nil: nothing does
	last  bool               // finish has the rest
}

// newMessageDisplay is nil unless a hook is about the event. The text of a
// subagent is on no screen.
func (e *EngineImpl) newMessageDisplay(ctx context.Context, d *deltaStream) *messageDisplay {
	cfg := d.cfg
	if cfg.Hooks == nil || isSubagent(cfg) || !cfg.Hooks.Matches(hooks.MessageDisplay, "", nil) {
		return nil
	}
	turn := ""
	if cfg.Task != nil {
		sum := sha256.Sum256([]byte(cfg.Task.ID))
		turn = uuid(sum[:16])
	}
	show := func(ctx context.Context, more map[string]any) *string {
		req := e.hookRequest(cfg, hooks.MessageDisplay)
		req.More = more
		more["turn_id"] = turn
		out := cfg.Hooks.Run(ctx, req, func(event string, data map[string]any) {
			switch {
			case event == "hooks.withheld":
				e.emit(cfg, event, data)
			case data["outcome"] != nil && data["outcome"] != "ok":
				slog.Debug("MessageDisplay hook", "command", data["command"], "outcome", data["outcome"], "error", data["error"], "exit_code", data["exit_code"])
			}
		})
		return out.Display
	}
	return &messageDisplay{d: d, ctx: ctx, whole: !taskFlag(cfg, "interactive"), show: show, id: randomUUID()}
}

func randomUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // it does not fail: crypto/rand ends the program instead
	return uuid(b)
}

// uuid writes 16 random bytes as a version 4 UUID.
func uuid(b []byte) string {
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// textLocked takes text of the stream.
func (p *messageDisplay) textLocked(s string) {
	p.buf.WriteString(s)
	p.got = p.buf.String() // no copy
	if !p.whole && p.busy == nil && p.linesLocked() > p.at {
		p.busy = make(chan struct{})
		go p.run(p.busy)
	}
}

// linesLocked is where the last complete line ends. Nothing but blank lines is
// no text yet.
func (p *messageDisplay) linesLocked() int {
	end := strings.LastIndexByte(p.got, '\n') + 1
	if strings.TrimSpace(p.got[:end]) == "" {
		return 0
	}
	return end
}

// run shows complete lines as long as there are any.
func (p *messageDisplay) run(done chan struct{}) {
	mu := &p.d.mu
	mu.Lock()
	defer mu.Unlock()
	defer func() { p.busy = nil; close(done) }()
	for !p.last {
		end := p.linesLocked()
		if end <= p.at {
			return
		}
		p.batchLocked(end, false)
	}
}

// batchLocked has the hooks see the message up to end and shows it. It lets go
// of the lock while they run.
func (p *messageDisplay) batchLocked(end int, final bool) {
	text, try := p.got[p.at:end], p.try
	ctx, stop := context.WithCancel(p.ctx)
	p.stop = stop
	more := map[string]any{"message_id": p.id, "index": p.index, "final": final, "delta": text}
	p.d.mu.Unlock()
	shown := p.show(ctx, more)
	stop()
	p.d.mu.Lock()
	if try != p.try {
		return
	}
	p.at, p.index = end, p.index+1
	if text == "" && (shown == nil || *shown == "") {
		return // the last call, after a line break
	}
	p.d.sent.WriteString(text)
	data := map[string]any{"text": text, "turn": p.d.turn}
	if shown != nil && *shown != text {
		data["display"] = *shown
	}
	p.d.e.emit(p.d.cfg, "model.delta", data)
}

// forgetLocked drops the message: the next attempt is another one.
func (p *messageDisplay) forgetLocked() {
	if p.try++; p.stop != nil {
		p.stop()
	}
	p.buf.Reset()
	p.got, p.at, p.index, p.id = "", 0, 0, randomUUID()
}

// finish shows the rest of the message, which is final as a whole, and returns
// when all of it is on the screen.
func (p *messageDisplay) finish(final string) {
	mu := &p.d.mu
	mu.Lock()
	defer mu.Unlock()
	p.last = true
	for p.busy != nil {
		busy := p.busy
		mu.Unlock()
		<-busy
		mu.Lock()
	}
	if !strings.HasPrefix(final, p.got[:p.at]) {
		p.d.restartLocked()
	}
	p.got = final
	if strings.TrimSpace(final) != "" {
		p.batchLocked(len(final), true)
	}
	p.last = false
}
