package runtime

// Background shells, as Claude Code's: a bash command the agent starts with
// run_in_background, or one the user moves to the background (ctrl+b) while
// the turn waits on it, keeps running after the turn ends. The registry is
// the server's, keyed by session, so later turns can read the output
// (shell_output), stop the shell (kill_shell), and hear when it ends.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// Shell states.
const (
	ShellRunning   = "running"
	ShellCompleted = "completed"
	ShellFailed    = "failed"
	ShellKilled    = "killed"
)

// backgroundLimit caps a background shell's run: long, but not forever.
const backgroundLimit = 24 * time.Hour

// shellLogLimit caps the live log kept per shell.
const shellLogLimit = 1 << 20

// ShellInfo is a shell's public state.
type ShellInfo struct {
	ID          string     `json:"id"`
	SessionID   string     `json:"session_id"`
	TaskID      string     `json:"task_id"`
	ToolCallID  string     `json:"tool_call_id,omitempty"`
	Command     string     `json:"command"`
	Description string     `json:"description,omitempty"`
	State       string     `json:"state"`
	Background  bool       `json:"background"` // false while a turn waits on it
	ExitCode    *int       `json:"exit_code,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	// Notified is true once the agent has been told the shell ended.
	Notified bool `json:"notified"`
	// Output is the live log (stdout and stderr interleaved), for GET of
	// one shell; lists leave it out.
	Output    string `json:"output,omitempty"`
	Truncated bool   `json:"output_truncated,omitempty"`
}

// Title is the description, else the command.
func (s ShellInfo) Title() string {
	if s.Description != "" {
		return s.Description
	}
	return s.Command
}

// shell is one running or finished command.
type shell struct {
	info     ShellInfo
	log      *shellLog
	cancel   context.CancelFunc
	done     chan struct{}
	promoted chan struct{} // closed when moved to the background
	result   *sandbox.ExecResult
	err      error
	stopped  bool // by kill
}

// Shells is the server's registry of shells. The zero value is not usable;
// use NewShells.
type Shells struct {
	// notes are other notices for a session (background agents).
	notes map[string][]string
	// agents counts each session's background agents still working;
	// changed is closed (and replaced) whenever one ends.
	agents  map[string]int
	changed chan struct{}
	mu      sync.Mutex
	shells  map[string]*shell
	seq     atomic.Int64
	// keep is how long finished shells stay listed.
	keep time.Duration
	// inboxes hold what the user typed while a session's turn runs.
	inboxes map[string]*inbox
}

// NewShells returns an empty registry.
func NewShells() *Shells {
	return &Shells{shells: map[string]*shell{}, keep: time.Hour}
}

// shellLog is a capped, concurrent log.
type shellLog struct {
	mu        sync.Mutex
	buf       []byte
	truncated bool
}

func (l *shellLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, p...)
	if over := len(l.buf) - shellLogLimit; over > 0 {
		// Keep the tail: the newest output matters most.
		l.buf = append([]byte(nil), l.buf[over:]...)
		l.truncated = true
	}
	return len(p), nil
}

func (l *shellLog) String() (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.buf), l.truncated
}

// start runs req on ex in a context of its own, so the shell outlives the
// turn that started it. background says whether a turn waits on it.
func (r *Shells) start(sessionID, taskID, callID, description string, ex sandbox.Executor, req sandbox.ExecRequest, background bool) *shell {
	id := fmt.Sprintf("sh_%d_%d", time.Now().Unix()%100000, r.seq.Add(1))
	ctx, cancel := context.WithCancel(context.Background())
	log := &shellLog{}
	req.Output = log
	if req.Timeout <= 0 || background {
		req.Timeout = backgroundLimit
	}
	req.Background = false
	sh := &shell{
		info: ShellInfo{ID: id, SessionID: sessionID, TaskID: taskID, ToolCallID: callID, Command: req.Command,
			Description: description, State: ShellRunning, Background: background, StartedAt: time.Now().UTC()},
		log: log, cancel: cancel, done: make(chan struct{}), promoted: make(chan struct{}),
	}
	if background {
		close(sh.promoted)
	}
	r.mu.Lock()
	r.prune()
	r.shells[id] = sh
	r.mu.Unlock()
	go func() {
		res, err := ex.Exec(ctx, req)
		now := time.Now().UTC()
		r.mu.Lock()
		sh.result, sh.err = res, err
		sh.info.EndedAt = &now
		switch {
		case sh.stopped:
			sh.info.State = ShellKilled
		case err != nil || res == nil:
			sh.info.State = ShellFailed
		default:
			code := res.ExitCode
			sh.info.ExitCode = &code
			sh.info.State = ShellCompleted
			if code != 0 || res.TimedOut {
				sh.info.State = ShellFailed
			}
		}
		if !sh.info.Background {
			// A turn was waiting: it reports the result itself.
			sh.info.Notified = true
		}
		r.mu.Unlock()
		cancel()
		close(sh.done)
	}()
	return sh
}

// prune drops finished shells older than keep. r.mu is held.
func (r *Shells) prune() {
	cut := time.Now().Add(-r.keep)
	for id, sh := range r.shells {
		if sh.info.EndedAt != nil && sh.info.EndedAt.Before(cut) && sh.info.Notified {
			delete(r.shells, id)
		}
	}
}

func (r *Shells) snapshot(sh *shell, withOutput bool) ShellInfo {
	info := sh.info
	if withOutput {
		info.Output, info.Truncated = sh.log.String()
	}
	return info
}

// List returns a session's shells ("" = all), oldest first.
func (r *Shells) List(sessionID string) []ShellInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []ShellInfo{}
	for _, sh := range r.shells {
		if sessionID == "" || sh.info.SessionID == sessionID {
			out = append(out, r.snapshot(sh, false))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

// Get returns one shell with its output.
func (r *Shells) Get(id string) (ShellInfo, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sh, ok := r.shells[id]
	if !ok {
		return ShellInfo{}, false
	}
	return r.snapshot(sh, true), true
}

// Kill stops a running shell; it reports whether the shell was running.
func (r *Shells) Kill(id string) (ShellInfo, bool) {
	r.mu.Lock()
	sh, ok := r.shells[id]
	if !ok {
		r.mu.Unlock()
		return ShellInfo{}, false
	}
	running := sh.info.State == ShellRunning
	if running {
		sh.stopped = true
	}
	r.mu.Unlock()
	if !running {
		info, _ := r.Get(id)
		return info, false
	}
	sh.cancel()
	<-sh.done
	info, _ := r.Get(id)
	return info, true
}

// Background moves the shells a task's turn is waiting on to the background
// (ctrl+b); it returns how many moved.
func (r *Shells) Background(taskID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, sh := range r.shells {
		if sh.info.TaskID == taskID && !sh.info.Background && sh.info.State == ShellRunning {
			sh.info.Background = true
			close(sh.promoted)
			n++
		}
	}
	return n
}

// TakeNotices returns, once each, the notices for a session's background
// shells that have ended, in Claude Code's words.
func (r *Shells) TakeNotices(sessionID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ended []*shell
	for _, sh := range r.shells {
		if sh.info.SessionID == sessionID && sh.info.EndedAt != nil && !sh.info.Notified {
			ended = append(ended, sh)
		}
	}
	sort.Slice(ended, func(i, j int) bool { return ended[i].info.EndedAt.Before(*ended[j].info.EndedAt) })
	out := make([]string, 0, len(ended))
	for _, sh := range ended {
		sh.info.Notified = true
		out = append(out, ShellNotice(sh.info))
	}
	out = append(out, r.notes[sessionID]...)
	delete(r.notes, sessionID)
	return out
}

// Notify queues a notice for the session's next turn (a background agent
// that finished, say), delivered with the shells' notices.
func (r *Shells) Notify(sessionID, notice string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.notes == nil {
		r.notes = map[string][]string{}
	}
	r.notes[sessionID] = append(r.notes[sessionID], notice)
}

// AgentStarted records a background agent working for a session.
func (r *Shells) AgentStarted(sessionID string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.agents == nil {
		r.agents = map[string]int{}
	}
	r.agents[sessionID]++
}

// AgentEnded records that a background agent finished, with the notice that
// carries its answer, and wakes WaitAgents.
func (r *Shells) AgentEnded(sessionID, notice string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.agents[sessionID] > 0 {
		r.agents[sessionID]--
	}
	if r.agents[sessionID] == 0 {
		delete(r.agents, sessionID)
	}
	if r.notes == nil {
		r.notes = map[string][]string{}
	}
	r.notes[sessionID] = append(r.notes[sessionID], notice)
	if r.changed != nil {
		close(r.changed)
		r.changed = nil
	}
}

// RunningAgents counts a session's background agents still working.
func (r *Shells) RunningAgents(sessionID string) int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.agents[sessionID]
}

// WaitAgents blocks until one of the session's background agents ends (true)
// or ctx is done (false). With none running it returns false at once, unless
// a notice is already waiting (true).
func (r *Shells) WaitAgents(ctx context.Context, sessionID string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	if len(r.notes[sessionID]) > 0 {
		r.mu.Unlock()
		return true
	}
	if r.agents[sessionID] == 0 {
		r.mu.Unlock()
		return false
	}
	if r.changed == nil {
		r.changed = make(chan struct{})
	}
	ch := r.changed
	r.mu.Unlock()
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}

// ShellNotice is the line the agent and the user see when a background
// shell ends.
func ShellNotice(s ShellInfo) string {
	switch {
	case s.State == ShellKilled:
		return fmt.Sprintf("Background command %q (shell %s) was stopped by the user.", s.Title(), s.ID)
	case s.ExitCode != nil:
		return fmt.Sprintf("Background command %q (shell %s) completed (exit code %d). Read its output with shell_output.", s.Title(), s.ID, *s.ExitCode)
	default:
		return fmt.Sprintf("Background command %q (shell %s) failed to run.", s.Title(), s.ID)
	}
}

// Running counts a session's running background shells.
func (r *Shells) Running(sessionID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, sh := range r.shells {
		if sh.info.SessionID == sessionID && sh.info.Background && sh.info.State == ShellRunning {
			n++
		}
	}
	return n
}

// Close stops every running shell (server shutdown).
func (r *Shells) Close() {
	r.mu.Lock()
	var running []string
	for id, sh := range r.shells {
		if sh.info.State == ShellRunning {
			running = append(running, id)
		}
	}
	r.mu.Unlock()
	for _, id := range running {
		r.Kill(id)
	}
}

// noticeMessage wraps notices for the model, as Claude Code's
// <task-notification>.
func noticeMessage(notices []string) string {
	return "<task-notification>\n" + strings.Join(notices, "\n") + "\n</task-notification>"
}

// markNotified records that the agent already knows a shell ended.
func (r *Shells) markNotified(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sh, ok := r.shells[id]; ok {
		sh.info.Notified = true
	}
}

// wait blocks until the shell ends, d passes, or ctx ends.
func (r *Shells) wait(ctx context.Context, id string, d time.Duration) {
	r.mu.Lock()
	sh, ok := r.shells[id]
	r.mu.Unlock()
	if !ok {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-sh.done:
	case <-t.C:
	case <-ctx.Done():
	}
}
