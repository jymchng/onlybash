package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// liveShareEvery is how often one command may print while others print too,
// so that a noisy one leaves the others in view. What it skips shows as "…".
const liveShareEvery = 2 * time.Second

// liveNameRunes bounds a command or a subagent's description in a label.
const liveNameRunes = 32

// LiveTasks is LiveOutput for several tasks at once: the phases of a
// goal-max run and their subagents. Every line says whose it is and is
// written whole. A nil LiveTasks does nothing.
type LiveTasks struct {
	c    *client.Client
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	share time.Duration // liveShareEvery, shorter in tests

	mu      sync.Mutex // guards the rest and every write
	w       io.Writer
	closed  bool
	seen    map[string]bool // task ids
	labels  map[string]int  // how many tasks had this label
	talking int             // running commands that have printed
}

// liveTask is one followed task.
type liveTask struct {
	t      *LiveTasks
	label  string
	calls  map[string]*liveTaskCall
	bashes int // commands started so far
}

type liveTaskCall struct {
	name    string // "#2 go test ./..."
	out     *LiveOutput
	at      time.Time
	pending *core.Event // the newest output, held back for the others
	timer   *time.Timer
}

// NewLiveTasks returns a LiveTasks reading from c and writing to w; nil is
// os.Stderr. Close ends it.
func NewLiveTasks(ctx context.Context, c *client.Client, w io.Writer) *LiveTasks {
	if w == nil {
		w = os.Stderr
	}
	ctx, stop := context.WithCancel(ctx)
	return &LiveTasks{c: c, ctx: ctx, stop: stop, share: liveShareEvery, w: w, seen: map[string]bool{}, labels: map[string]int{}}
}

// Println writes one line between the live ones.
func (t *LiveTasks) Println(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fmt.Fprintln(t.w, line)
}

// Follow shows what the commands of taskID, and of the subagents it starts,
// print from here on. Following a task twice is following it once.
func (t *LiveTasks) Follow(taskID, label string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.follow(taskID, label)
}

func (t *LiveTasks) follow(taskID, label string) {
	if t.closed || taskID == "" || t.seen[taskID] {
		return
	}
	t.seen[taskID] = true
	if t.labels[label]++; t.labels[label] > 1 {
		label = fmt.Sprintf("%s (%d)", label, t.labels[label])
	}
	lt := &liveTask{t: t, label: label, calls: map[string]*liveTaskCall{}}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		defer lt.end()
		var seq int64
		for done := false; !done && t.ctx.Err() == nil; {
			// It reconnects by itself for a while; whether the run goes on
			// after a longer silence is for the caller to say.
			err := t.c.FollowEvents(t.ctx, taskID, seq, func(ev *core.Event) {
				seq = max(seq, ev.Seq)
				switch ev.Type {
				case "task.completed", "task.failed", "task.cancelled":
					done = true
				}
				lt.see(ev)
			})
			if client.IsNotFound(err) {
				return
			}
		}
	}()
}

// Close waits up to wait for the followed tasks to end, then stops
// following. Nothing is written after it returns.
func (t *LiveTasks) Close(wait time.Duration) {
	if t == nil {
		return
	}
	timer := time.AfterFunc(wait, t.stop)
	t.wg.Wait()
	timer.Stop()
	t.stop()
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
}

func (lt *liveTask) see(ev *core.Event) {
	t := lt.t
	t.mu.Lock()
	defer t.mu.Unlock()
	str := func(k string) string { s, _ := ev.Data[k].(string); return s }
	id := str("tool_call_id")
	call := lt.calls[id]
	switch ev.Type {
	case "tool.start":
		if str("tool") == "bash" {
			lt.start(id, str("command"))
		}
	case "subagent.started":
		name := liveName(str("description"))
		if name == "" {
			name = liveName(str("agent_name"))
		}
		t.follow(str("child_task_id"), lt.label+" · "+name)
	case "tool.output":
		if call == nil {
			call = lt.start(id, "")
		}
		if call.out == nil {
			call.out = NewLiveOutput(labelWriter{lt, call})
			t.talking++
		}
		if left := t.share - time.Since(call.at); t.talking > 1 && left > 0 {
			call.pending = ev
			if call.timer == nil {
				call.timer = time.AfterFunc(left, func() { lt.flush(call) })
			}
			return
		}
		call.show(ev)
	case "tool.end":
		if call != nil {
			lt.finish(id, call)
		}
	}
}

func (lt *liveTask) start(id, command string) *liveTaskCall {
	lt.bashes++
	call := &liveTaskCall{name: strings.TrimSpace(fmt.Sprintf("#%d %s", lt.bashes, liveName(command)))}
	lt.calls[id] = call
	return call
}

// show prints ev, which includes whatever was held back.
func (c *liveTaskCall) show(ev *core.Event) {
	c.pending, c.at = nil, time.Now()
	c.out.See(ev)
}

// flush prints what was held back once the others have had their time.
func (lt *liveTask) flush(c *liveTaskCall) {
	lt.t.mu.Lock()
	defer lt.t.mu.Unlock()
	c.timer = nil
	if c.pending != nil && !lt.t.closed {
		c.show(c.pending)
	}
}

func (lt *liveTask) finish(id string, c *liveTaskCall) {
	defer delete(lt.calls, id) // still one of them while its last lines print
	if c.timer != nil {
		c.timer.Stop()
	}
	if c.out == nil {
		return
	}
	if c.pending != nil {
		c.show(c.pending)
	}
	c.out.See(&core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": id}})
	lt.t.talking--
}

// end finishes the calls whose end was not seen.
func (lt *liveTask) end() {
	lt.t.mu.Lock()
	defer lt.t.mu.Unlock()
	for id, c := range lt.calls {
		lt.finish(id, c)
	}
}

// labelWriter puts the owner before each line LiveOutput writes. The command
// is named only while another one of the same task runs.
type labelWriter struct {
	lt   *liveTask
	call *liveTaskCall
}

func (w labelWriter) Write(p []byte) (int, error) {
	label := w.lt.label
	if len(w.lt.calls) > 1 {
		label += " · " + w.call.name
	}
	line := strings.TrimPrefix(string(p), "  ⎿ ")
	if _, err := io.WriteString(w.lt.t.w, "  ⎿ ["+label+"] "+line); err != nil {
		return 0, err
	}
	return len(p), nil
}

// liveName is s as one short line that cannot drive the terminal.
func liveName(s string) string {
	return clipRunes(plainLine(strings.Join(strings.Fields(s), " ")), liveNameRunes)
}

// clipRunes cuts s to n runes, ending in "…" when cut.
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
