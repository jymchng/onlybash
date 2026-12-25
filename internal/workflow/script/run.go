package script

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/errs"
)

// Call is an agent() call of a script.
type Call struct {
	ID     int
	Prompt string
	// Phase is the title of the phase() before it, or empty.
	Phase string
	Options
}

// Options are the second argument of agent().
type Options struct {
	Label     string          `json:"label"`
	Model     string          `json:"model"`
	AgentType string          `json:"agentType"`
	Isolation string          `json:"isolation"`
	Schema    json.RawMessage `json:"schema"`
	StallMs   int64           `json:"stallMs"`
	// MaxTurns ends the agent after so many model turns; the last one is for
	// its answer. 0 is no limit.
	MaxTurns int `json:"maxTurns"`
}

// Runner runs scripts. The zero value uses this program as the engine.
type Runner struct {
	// Agent does the work of one agent() call and returns its answer as JSON;
	// nil stands for null. An error reaches the script. It is called on a
	// goroutine of its own, at most AtOnce at the same time.
	Agent func(context.Context, Call) (json.RawMessage, error)
	// Note tells of phase() and log(), in their order. It must not block.
	Note func(kind, text string)

	// Queued tells of a call before it waits for its turn, in the order of the
	// calls. It must not block.
	Queued func(Call)

	// Saved are the answers of an earlier run. An agent() call that has one is
	// not made; Reused tells of it, after Queued.
	Saved  []Answer
	Reused func(Call, json.RawMessage)
	// Answered tells of each answer that the script gets, a saved one too, in
	// their order: what Saved is for the next run. null and errors are not
	// among them. It must not block.
	Answered func(Answer)

	AtOnce int // agents at the same time; 0: 16

	// Compute is how long the script may work without waiting for an agent;
	// 0: 30 seconds.
	Compute time.Duration
	// Memory is how much the engine's process may use; 0: 512 MB.
	Memory int64
	// Command starts the engine; nil: this program with EngineArg.
	Command []string
}

// MaxEngines is how many scripts run at once in this process.
const MaxEngines = 4

var (
	engines    atomic.Int32
	unconfined sync.Once
)

// ErrBusy: MaxEngines scripts run already.
var ErrBusy = errs.Errorf("%d workflows run already; wait for one to end, or stop one", MaxEngines)

// Run runs a script to its end and returns what it returned, as JSON. args is
// the script's global of that name, as JSON; nil leaves it undefined. When ctx
// ends, the engine and every agent of the script do too.
func (r Runner) Run(ctx context.Context, src string, args json.RawMessage) (json.RawMessage, error) {
	if len(src) > MaxScript {
		return nil, errs.Errorf("the script is longer than %d bytes", MaxScript)
	}
	if len(args) > MaxResult {
		return nil, errs.Errorf("args are longer than %d bytes", MaxResult)
	}
	if engines.Add(1) > MaxEngines {
		engines.Add(-1)
		return nil, ErrBusy
	}
	defer engines.Add(-1)
	r.AtOnce = orDefault(r.AtOnce, 16)
	r.Compute = orDefault(r.Compute, 30*time.Second)
	r.Memory = orDefault(r.Memory, 512<<20)
	if r.Command == nil {
		r.Command = []string{ownProgram(), EngineArg}
	}

	ctx, cancel := context.WithCancel(ctx)
	run := &run{Runner: r, ctx: ctx, slots: make(chan struct{}, r.AtOnce)}
	// Agents first hear that they are to stop, and are gone when Run returns.
	defer run.agents.Wait()
	defer cancel()
	return run.do(src, args)
}

func orDefault[T int | int64 | time.Duration](v, def T) T {
	if v == 0 {
		return def
	}
	return v
}

type run struct {
	Runner
	ctx    context.Context
	slots  chan struct{}
	agents sync.WaitGroup

	replay *replay

	in      io.WriteCloser
	writing sync.Mutex

	mu    sync.Mutex  // never held while the engine is waited for
	sent  int         // results
	clock *time.Timer // runs while the engine computes
	why   string      // it was ended for this
	gone  bool        // its process id may belong to another by now

	calls, phases, logs int
}

func (r *run) do(src string, args json.RawMessage) (json.RawMessage, error) {
	dir, err := os.MkdirTemp("", "onlybash-workflow-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	// Nothing of ours goes along: no variable, no open file, and an empty
	// folder to stand in.
	cmd := exec.Command(r.Command[0], r.Command[1:]...)
	cmd.Dir, cmd.Env = dir, []string{}
	stderr := &head{}
	cmd.Stderr = stderr
	confine(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, errs.Errorf("start the workflow engine: %w", err)
	}
	r.in = in
	end := func(why string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.why == "" {
			r.why = why
		}
		if !r.gone {
			killGroup(cmd.Process)
		}
	}
	r.replay = newReplay(r.Saved, func(a Answer) { r.send(Order{ID: a.ID, Value: a.Value}, a.Key) })
	go r.replay.run()
	defer r.replay.close()
	stop := context.AfterFunc(r.ctx, func() { end("it was stopped") })
	defer stop()
	tooLong := fmt.Sprintf("it computed for more than %s without waiting for an agent", r.Compute)
	r.clock = time.AfterFunc(r.Compute, func() { end(tooLong) })
	defer r.clock.Stop()
	watched := make(chan struct{})
	go watchMemory(cmd.Process.Pid, r.Memory+r.Memory/2, watched, func() { end(outOfMemory) })

	// On a goroutine of its own: an engine that does not read must not hold
	// up what ends it.
	go r.send(Order{Script: src, Args: args, Memory: r.Memory}, "")
	value, err := r.listen(bufio.NewReaderSize(out, 64<<10))
	if err != nil {
		end("")
	}
	close(watched)
	in.Close()
	r.mu.Lock()
	why := r.why
	r.mu.Unlock()
	// It has nothing left to do; one that goes on all the same is ended.
	last := time.AfterFunc(2*time.Second, func() { end("") })
	werr := cmd.Wait()
	last.Stop()
	if _, missing, ok := strings.Cut(stderr.String(), Unconfined); ok {
		unconfined.Do(func() {
			slog.Warn("workflow scripts keep the rights of this user: the kernel cannot take them away", "missing", strings.TrimSpace(missing))
		})
	}
	r.mu.Lock()
	r.gone = true
	why = firstNonEmpty(why, r.why)
	r.mu.Unlock()
	switch {
	case r.ctx.Err() != nil:
		return nil, r.ctx.Err()
	case why != "":
		return nil, errs.Errorf("the workflow script was ended: %s", why)
	case errors.Is(err, io.EOF):
		return nil, gone(werr, stderr.String())
	}
	return value, err
}

const outOfMemory = "it used too much memory"

// gone says why an engine ended without a last message.
func gone(err error, stderr string) error {
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == ExitMemory,
		strings.Contains(stderr, "out of memory"), strings.Contains(stderr, "cannot allocate memory"):
		return errs.Errorf("the workflow script was ended: %s", outOfMemory)
	case strings.Contains(stderr, "stack overflow"), strings.Contains(stderr, "stack exceeds"):
		return errs.Errorf("the workflow script was ended: it is nested too deeply")
	}
	slog.Warn("workflow engine ended", "err", err, "stderr", stderr)
	// A crash of Go's own runtime, outside every goroutine. The collector does
	// that when the system refuses it memory: it does not check each answer.
	if strings.HasPrefix(stderr, "SIGSEGV") && strings.Contains(stderr, "\ngoroutine 0 ") {
		return errs.Errorf("the workflow script was ended: %s", outOfMemory)
	}
	return errs.Errorf("the workflow engine ended by itself: %v", err)
}

// listen reads the engine's messages until its last one.
func (r *run) listen(out *bufio.Reader) (json.RawMessage, error) {
	for {
		line, err := readLine(out)
		if err != nil {
			return nil, err
		}
		var m Report
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, broken("a message that is not JSON")
		}
		switch m.Kind {
		case KindAgent:
			err = r.call(m)
		case KindPhase:
			r.phases++
			err = r.note(m, r.phases)
		case KindLog:
			r.logs++
			err = r.note(m, r.logs)
		case KindIdle:
			r.mu.Lock()
			if m.Seen == r.sent {
				r.clock.Stop()
				r.replay.waits(true)
			}
			r.mu.Unlock()
		case KindError:
			return nil, errors.New(clip(m.Text, MaxNote))
		case KindDone:
			if len(m.Value) > MaxResult {
				return nil, broken("a result that is too long")
			}
			return m.Value, nil
		default:
			err = broken("a message of an unknown kind")
		}
		if err != nil {
			return nil, err
		}
	}
}

func broken(what string) error { return errs.Errorf("the workflow engine sent %s", what) }

func (r *run) note(m Report, count int) error {
	if count > MaxNotes+1 || len(m.Text) > MaxNote+utf8.UTFMax {
		return broken("too many or too long notes")
	}
	if r.Note != nil {
		r.Note(m.Kind, m.Text)
	}
	return nil
}

func (r *run) call(m Report) error {
	r.calls++
	if r.calls > MaxAgents || m.ID != r.calls {
		return broken("a call of an agent out of turn")
	}
	if len(m.Prompt) > MaxPrompt || len(m.Options) > MaxOption || len(m.Phase) > MaxNote+utf8.UTFMax {
		return broken("a call of an agent that is too long")
	}
	c := Call{ID: m.ID, Prompt: m.Prompt, Phase: m.Phase}
	if len(m.Options) > 0 {
		if err := json.Unmarshal(m.Options, &c.Options); err != nil {
			go r.send(Order{ID: m.ID, Error: "agent(): " + optionProblem(err)}, "")
			return nil
		}
	}
	if r.Queued != nil {
		r.Queued(c)
	}
	key := callKey(m)
	if a, ok := r.replay.call(m.ID, key); ok {
		if r.Reused != nil {
			r.Reused(c, a.Value)
		}
		return nil
	}
	r.agents.Go(func() {
		select {
		case r.slots <- struct{}{}:
		case <-r.ctx.Done():
			return
		}
		value, err := r.Agent(r.ctx, c)
		<-r.slots
		o := Order{ID: c.ID, Value: value}
		switch {
		case err != nil:
			o.Error, o.Value = firstNonEmpty(clip(err.Error(), MaxNote), "failed"), nil
		case len(value) > MaxResult:
			o.Error, o.Value = fmt.Sprintf("the answer is longer than %d bytes", MaxResult), nil
		}
		r.send(o, key)
	})
	return nil
}

func optionProblem(err error) string {
	var t *json.UnmarshalTypeError
	if errors.As(err, &t) {
		return fmt.Sprintf("the option %s cannot be a %s", t.Field, t.Value)
	}
	return "the options are not an object"
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// send tells the engine something; key is the call's that o answers.
func (r *run) send(o Order, key string) {
	b, err := json.Marshal(o)
	if err != nil { // a value that is no JSON
		o = Order{ID: o.ID, Error: "the answer is not JSON"}
		b, _ = json.Marshal(o)
	}
	r.writing.Lock()
	defer r.writing.Unlock()
	if o.ID > 0 {
		r.mu.Lock()
		r.sent++
		r.clock.Reset(r.Compute)
		r.replay.waits(false)
		r.mu.Unlock()
		if r.Answered != nil && o.Error == "" && len(o.Value) > 0 && string(o.Value) != "null" {
			r.Answered(Answer{o.ID, key, o.Value})
		}
	}
	_, _ = r.in.Write(append(b, '\n')) // an engine that is gone is noticed elsewhere
}

// readLine reads up to the next newline, and no more than maxLine bytes.
func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		line = append(line, part...)
		switch {
		case len(line) > maxLine:
			return nil, broken("a message that is too long")
		case err == nil:
			return bytes.TrimSpace(line), nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return nil, io.EOF // whatever happened to the pipe: no message comes
		}
	}
}

// clip cuts s to n bytes, between two characters.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// head keeps the beginning of what is written: a Go program that dies says
// first why.
type head struct {
	mu sync.Mutex
	b  []byte
}

func (t *head) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p[:min(len(p), 4<<10-len(t.b))]...)
	return len(p), nil
}

func (t *head) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}
