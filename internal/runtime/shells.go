package runtime

// Background shells, as Claude Code's: a bash command the agent starts with
// run_in_background, or one the user moves to the background (ctrl+b) while
// the turn waits on it, keeps running after the turn ends. The registry is
// the server's, keyed by session, so later turns can read the output
// (shell_output), stop the shell (kill_shell), and hear when it ends.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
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
	_           [0]func()
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	TaskID      string `json:"task_id"`
	ToolCallID  string `json:"tool_call_id,omitempty"`
	Command     string `json:"command"`
	Description string `json:"description,omitempty"`
	State       string `json:"state"`
	Background  bool   `json:"background"` // false while a turn waits on it
	// Unsandboxed: approved to run outside the sandbox (PRD-061). ReadOnly:
	// confined to a read-only one.
	Unsandboxed bool       `json:"unsandboxed,omitempty"`
	ReadOnly    bool       `json:"-"`
	ExitCode    *int       `json:"exit_code,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	// ElapsedMS is how long it ran, or runs so far. The two times are those of
	// the computer's clock, which may have been set in between.
	ElapsedMS int64 `json:"elapsed_ms"`
	// Notified is true once the agent has been told the shell ended.
	Notified bool `json:"notified"`
	// WakeHeld is set in lists when the agent will only hear of the end
	// with the session's next prompt: no turn starts for it (PRD-065).
	WakeHeld bool `json:"wake_held,omitempty"`
	// Output is the live log (stdout and stderr interleaved), for GET of
	// one shell; lists leave it out.
	Output    string `json:"output,omitempty"`
	Truncated bool   `json:"output_truncated,omitempty"`
	// OutputPath is the file holding the complete output when it outgrew
	// the tool result (PRD-046); "" when it did not.
	OutputPath string `json:"output_path,omitempty"`
	// OutputBytes is how many bytes the command has written so far.
	OutputBytes int64 `json:"output_bytes,omitempty"`
	// NextOffset and Gap answer a read from an offset (PRD-048): the
	// offset to ask for next, and whether output before the returned bytes
	// was dropped from the live log.
	NextOffset *int64 `json:"next_offset,omitempty"`
	Gap        bool   `json:"gap,omitempty"`
	// NotifyOn is the pattern whose matching lines the agent hears of,
	// Matches how many there were so far, and PendingNotice whether the
	// agent has yet to be told of some, or of the end (PRD-065).
	NotifyOn      string `json:"notify_on,omitempty"`
	Matches       int    `json:"matches,omitempty"`
	PendingNotice bool   `json:"pending_notice,omitempty"`
	// MCP marks a call to an MCP server that went to the background.
	MCP bool `json:"mcp,omitempty"`
	// Monitor is the plugin whose monitor this is (monitors.go).
	Monitor string `json:"monitor,omitempty"`
	// Own is a "!" command of the person (own_command.go).
	Own bool `json:"own,omitempty"`
	// Workflow is what a workflow script's run did so far (PRD-081).
	Workflow *ScriptInfo `json:"workflow,omitempty"`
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
	watch    *lineMatcher // notify_on; nil without
	cancel   context.CancelFunc
	done     chan struct{}
	promoted chan struct{} // closed when moved to the background
	result   *sandbox.ExecResult
	err      error
	stopped  bool          // by kill
	awaited  bool          // a run that nobody wakes later waits for it: moved to the background at its limit, or started there in print mode
	overdue  bool          // stopped at the time limit for background commands
	script   *scriptRun    // of a workflow; nil for a command
	call     *externalCall // of an MCP server's tool; nil for a command

	startedNo, endedNo int64     // the order in which they were recorded
	began, ended       time.Time // with the reading that setting the clock does not change
}

// Shells is the server's registry of shells. The zero value is not usable;
// use NewShells.
type Shells struct {
	// notes are other notices for a session (background agents).
	notes map[string]*notices
	// agents counts each session's background agents still working;
	// changed is closed (and replaced) whenever one ends.
	agents map[string]int
	// agentNames are those started as InBackground, by session.
	agentNames map[string][]string
	// skillForks are the skills that a subagent works on in the background,
	// each after its session.
	skillForks map[[2]string]bool
	changed    chan struct{}
	mu         sync.Mutex
	shells     map[string]*shell
	seq        atomic.Int64
	ends       int64 // how many commands have ended
	// keep is how long finished shells stay listed.
	keep time.Duration
	// inboxes hold what the user typed while a session's turn runs.
	inboxes map[string][]*inbox
	heard   []heardMessage // see remember
	// onNotice hears of notices worth a turn (PRD-065); agentNotes counts
	// those of notes that came from AgentEnded.
	onNotice   func(sessionID string)
	agentNotes map[string]int
	// asides are from Aside.
	asides map[string][]aside
	// sessionNotes are the sessions with notes from NotifyWake.
	sessionNotes map[string]bool
	// messages are what other agents wrote to a session and no turn has read;
	// replies are the Reply of those a turn has read, by turn.
	messages map[string][]*SessionMessage
	replies  map[string][]map[string]string
}

// SetOnNotice installs fn, called (without the registry's lock) when a
// notice worth waking an idle session is pending: a background shell ended or
// printed a first line it watches for, or a background agent finished. Notify's notes only wait for the next turn.
func (r *Shells) SetOnNotice(fn func(sessionID string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onNotice = fn
}

func (r *Shells) noticed(sessionID string) {
	r.mu.Lock()
	fn := r.onNotice
	r.mu.Unlock()
	if fn != nil && sessionID != "" {
		fn(sessionID)
	}
}

// PendingWake says what an idle session should be woken for (core.WakeShell,
// core.WakeOutput, core.WakeAgent or core.WakeSession), "" when nothing worth
// a turn is waiting.
func (r *Shells) PendingWake(sessionID string) string {
	if r == nil || sessionID == "" {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	kind := ""
	for _, sh := range r.shells {
		if sh.info.SessionID != sessionID {
			continue
		}
		if sh.info.EndedAt != nil && !sh.info.Notified {
			return core.WakeShell
		}
		if sh.watch.has() {
			kind = core.WakeOutput
		}
	}
	if kind == "" && r.agentNotes[sessionID] > 0 {
		kind = core.WakeAgent
	}
	if kind == "" && r.sessionNotes[sessionID] {
		kind = core.WakeSession
	}
	return kind
}

// NewShells returns an empty registry.
func NewShells() *Shells {
	return &Shells{shells: map[string]*shell{}, keep: time.Hour}
}

// shellLog is a shell's live log: the newest shellLogLimit bytes in a ring,
// so a write costs O(len(p)) however much the command prints (PRD-046; the
// old slice copied the whole window on every write once full). total counts
// every byte written, so readers can follow the log by offset (PRD-048).
// When spill is set every byte also goes to a file on disk, so the complete
// output stays readable after the caps.
type shellLog struct {
	mu    sync.Mutex
	ring  []byte // allocated up to shellLogLimit as output arrives
	start int    // index of the oldest byte once the ring is full
	total int64  // bytes ever written
	spill *spillFile
}

func (l *shellLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(p)
	l.total += int64(n)
	if l.spill != nil {
		l.spill.write(p)
	}
	if len(p) >= shellLogLimit {
		// Only the newest window of this write survives.
		l.ring = append(l.ring[:0], p[len(p)-shellLogLimit:]...)
		l.start = 0
		return n, nil
	}
	if room := shellLogLimit - len(l.ring); room > 0 {
		k := min(room, len(p))
		if len(l.ring)+k > cap(l.ring) {
			// Grow by doubling up to the limit: about 2x the final window
			// allocated in all, instead of append's slower growth.
			grown := make([]byte, len(l.ring), min(shellLogLimit, max(4096, 2*cap(l.ring), len(l.ring)+k)))
			copy(grown, l.ring)
			l.ring = grown
		}
		l.ring = append(l.ring, p[:k]...)
		p = p[k:]
	}
	for len(p) > 0 {
		k := copy(l.ring[l.start:], p)
		p = p[k:]
		l.start = (l.start + k) % shellLogLimit
	}
	return n, nil
}

// bytesLocked is the retained window, oldest first. l.mu is held.
func (l *shellLog) bytesLocked() []byte {
	if len(l.ring) < shellLogLimit || l.start == 0 {
		return append([]byte(nil), l.ring...)
	}
	out := make([]byte, 0, shellLogLimit)
	out = append(out, l.ring[l.start:]...)
	return append(out, l.ring[:l.start]...)
}

// String is the retained window and whether older output was dropped.
func (l *shellLog) String() (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.bytesLocked()), l.total > int64(len(l.ring))
}

// ReadFrom returns the bytes written since offset (at most max bytes when
// max > 0, the oldest first), the offset to read from next, and whether
// output between offset and the oldest retained byte was dropped.
func (l *shellLog) ReadFrom(offset int64, max int) (data []byte, next int64, gap bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	oldest := l.total - int64(len(l.ring))
	if offset < oldest {
		offset, gap = oldest, true
	}
	if offset > l.total {
		offset = l.total
	}
	size := l.total - offset
	if max > 0 {
		size = min(size, int64(max))
	}
	// Only what is asked for is copied: a turn that waits looks at the newest
	// lines four times a second.
	data = make([]byte, size)
	if size > 0 {
		from := (l.start + int(offset-oldest)) % len(l.ring)
		n := copy(data, l.ring[from:])
		copy(data[n:], l.ring)
	}
	return data, offset + int64(len(data)), gap
}

// Total is how many bytes the command has written.
func (l *shellLog) Total() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.total
}

// spillFile keeps a command's complete output on disk once it outgrows what
// a tool result can carry (PRD-046). Output below threshold stays in memory
// and no file is made; past it the buffered bytes and everything after go to
// path, up to limit bytes.
type spillFile struct {
	path      string
	threshold int
	limit     int64
	buf       []byte
	f         *os.File
	written   int64
	failed    bool
	cut       bool
	looked    int64 // bytes since the last look at the disk
}

// The outputs of many commands at once must not fill the disk: the conversations
// are saved there too (card #530).
const diskLookEvery = 1 << 20

var diskKeep uint64 = 512 << 20 // tests change it

// spillLimit caps one spill file (ONLYBASH_TOOL_OUTPUT_SPILL_MAX bytes).
func spillLimit() int64 {
	if n, ok := envvar.Int("ONLYBASH_TOOL_OUTPUT_SPILL_MAX"); ok && n > 0 {
		return int64(n)
	}
	return 64 << 20
}

func (s *spillFile) write(p []byte) {
	if s.failed || s.cut {
		return
	}
	if s.f == nil {
		if len(s.buf)+len(p) <= s.threshold {
			s.buf = append(s.buf, p...)
			return
		}
		if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
			s.failed = true
			return
		}
		f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			s.failed = true
			return
		}
		s.f = f
		p = append(s.buf, p...)
		s.buf = nil
	}
	if room := s.limit - s.written; int64(len(p)) > room {
		p = p[:max(0, room)]
		s.cut = true
	}
	n, err := s.f.Write(p)
	s.written += int64(n)
	if s.looked += int64(n); s.looked >= diskLookEvery && !s.cut && err == nil {
		s.looked = 0
		if free, ok := diskFree(filepath.Dir(s.path)); ok && free < diskKeep {
			s.cut = true
			_, _ = fmt.Fprintf(s.f, "\n... [output cut at %d bytes: the disk has less than %d MB free] ...\n", s.written, diskKeep>>20)
			return
		}
	}
	if err != nil {
		s.failed = true
	}
	if s.cut {
		_, _ = fmt.Fprintf(s.f, "\n... [output cut at %d bytes (ONLYBASH_TOOL_OUTPUT_SPILL_MAX)] ...\n", s.limit)
	}
}

// close finishes the file; it returns the path when one was written.
func (s *spillFile) close() string {
	if s == nil || s.f == nil {
		return ""
	}
	err := s.f.Close()
	s.f = nil
	if s.failed || err != nil {
		_ = os.Remove(s.path) // a part would pass for the whole output
		return ""
	}
	return s.path
}

// start is startWatched without a pattern.
func (r *Shells) start(sessionID, taskID, callID, description string, ex sandbox.Executor, req sandbox.ExecRequest, background bool, spillDir string, spillAt int) *shell {
	return r.startWatched(sessionID, taskID, callID, description, ex, req, background, nil, spillDir, spillAt)
}

// startWatched runs req on ex in a context of its own, so the shell outlives the
// turn that started it. background says whether a turn waits on it.
//
// Lines of a background shell that match notify (nil for none) are reported
// to the agent (PRD-065).
//
// When spillDir is set, output beyond spillAt bytes is also kept whole in
// spillDir/<shell id>.log (PRD-046).
func (r *Shells) startWatched(sessionID, taskID, callID, description string, ex sandbox.Executor, req sandbox.ExecRequest, background bool, notify *regexp.Regexp, spillDir string, spillAt int) *shell {
	no := r.seq.Add(1)
	id := fmt.Sprintf("sh_%d_%d", time.Now().Unix()%100000, no)
	ctx, cancel := context.WithCancel(sandbox.For(context.Background(), sessionID))
	log := &shellLog{}
	if spillDir != "" && spillAt > 0 {
		log.spill = &spillFile{path: filepath.Join(spillDir, id+".log"), threshold: spillAt, limit: spillLimit()}
	}
	req.Output = log
	if req.Timeout <= 0 || background {
		req.Timeout = backgroundLimit
	}
	req.Background = false
	req.NotAfterUs = true // nobody could see or stop it
	sh := &shell{
		startedNo: no, began: time.Now(),
		info: ShellInfo{ID: id, SessionID: sessionID, TaskID: taskID, ToolCallID: callID, Command: req.Command,
			Description: description, State: ShellRunning, Background: background, StartedAt: time.Now().UTC(),
			Unsandboxed: req.Unsandboxed, ReadOnly: req.ReadOnly},
		log: log, cancel: cancel, done: make(chan struct{}), promoted: make(chan struct{}),
	}
	if background {
		close(sh.promoted)
	}
	if notify != nil && background {
		sh.info.NotifyOn = notify.String()
		sh.watch = &lineMatcher{log: log, re: notify, onFirst: func() { r.noticed(sessionID) }}
		req.Output = sh.watch
	}
	if m, ok := ex.(*monitorRun); ok {
		sh.info.Monitor = m.plugin
		sh.watch = &lineMatcher{log: log, plugin: m.plugin, onFirst: func() { r.noticed(sessionID) }}
		req.Output = sh.watch
	}
	call, _ := ex.(*externalCall)
	if sh.call = call; call != nil {
		sh.info.MCP, sh.info.StartedAt, sh.began = true, call.from.UTC(), call.from
	}
	if own, ok := ex.(*ownCommand); ok {
		id = own.shellID()
		sh.info.ID, sh.info.Own, sh.info.StartedAt, sh.began = id, true, own.run.Started.UTC(), own.run.Started
	}
	if s, ok := ex.(*scriptRun); ok {
		sh.script, sh.info.Notified = s, true // it tells of its end itself
	}
	r.mu.Lock()
	r.prune()
	r.shells[id] = sh
	r.mu.Unlock()
	go func() {
		res, err := ex.Exec(ctx, req)
		log.mu.Lock()
		spilled := log.spill.close()
		log.mu.Unlock()
		sh.watch.flush()
		ended := time.Now()
		now := ended.UTC()
		r.mu.Lock()
		sh.ended = ended
		sh.result, sh.err = res, err
		if sh.call != nil {
			spilled = sh.call.kept
		}
		sh.info.OutputPath = spilled
		sh.info.EndedAt = &now
		r.ends++
		sh.endedNo = r.ends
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
		if sh.info.Monitor != "" {
			r.monitorEnded(sh)
		}
		tell := !sh.info.Notified
		r.wakeWaiting()
		r.mu.Unlock()
		cancel()
		close(sh.done)
		if tell {
			r.noticed(sessionID)
		}
	}()
	return sh
}

// forget drops a finished shell a turn waited on: the turn has its result,
// and the log (up to shellLogLimit) would only fill the server's memory. A
// shell moved to the background stays, for shell_output.
func (r *Shells) forget(sh *shell) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sh.info.EndedAt != nil && !sh.info.Background {
		delete(r.shells, sh.info.ID)
	}
}

// prune drops finished shells older than keep. r.mu is held.
func (r *Shells) prune() {
	for id, sh := range r.shells {
		if sh.info.EndedAt != nil && time.Since(sh.ended) > r.keep && sh.info.Notified {
			delete(r.shells, id)
		}
	}
}

// ran is how long the shell ran, or runs so far.
func (sh *shell) ran() time.Duration { return ranFor(sh.began, sh.ended) }

func ranFor(began, ended time.Time) time.Duration {
	switch {
	case began.IsZero():
		return 0
	case ended.IsZero():
		return time.Since(began)
	}
	return ended.Sub(began)
}

func (r *Shells) snapshot(sh *shell, withOutput bool) ShellInfo {
	info := sh.info
	info.ElapsedMS = sh.ran().Milliseconds()
	info.OutputBytes = sh.log.Total()
	if sh.watch != nil {
		info.Matches = sh.watch.count()
	}
	info.PendingNotice = sh.info.Background && ((info.EndedAt != nil && !info.Notified) || sh.watch.has())
	if sh.script != nil {
		info.Workflow = sh.script.snapshot(withOutput)
	}
	if withOutput {
		info.Output, info.Truncated = sh.log.String()
	}
	return info
}

// List returns a session's shells ("" = all), oldest first.
func (r *Shells) List(sessionID string) []ShellInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	var list []*shell
	for _, sh := range r.shells {
		if sessionID == "" || sh.info.SessionID == sessionID {
			list = append(list, sh)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].startedNo < list[j].startedNo })
	out := []ShellInfo{}
	for _, sh := range list {
		out = append(out, r.snapshot(sh, false))
	}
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

// ReadOutput returns a shell with only the output written since offset (at
// most max bytes when max > 0), for clients that follow a running shell
// without downloading the whole log each time (PRD-048).
func (r *Shells) ReadOutput(id string, offset int64, max int) (ShellInfo, bool) {
	r.mu.Lock()
	sh, ok := r.shells[id]
	if !ok {
		r.mu.Unlock()
		return ShellInfo{}, false
	}
	info := r.snapshot(sh, false)
	r.mu.Unlock()
	data, next, gap := sh.log.ReadFrom(offset, max)
	info.Output, info.NextOffset, info.Gap = string(data), &next, gap
	return info, true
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
	if running && sh.script != nil {
		sh.script.end(context.Canceled)
	}
	if running {
		sh.cancel()
		<-sh.done
	}
	// Not by id: the turn that waited on it may have dropped it already.
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot(sh, true), running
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
// shells that have ended or printed lines they watch for, in Claude Code's
// words.
func (r *Shells) TakeNotices(sessionID string) []string {
	return r.takeNotices(sessionID, "", true).texts
}

// TakeEndNotices is TakeNotices without the matches of commands still
// running: a turn about to finish takes only these, or a command that keeps
// matching would keep it from ever ending. The others wake the session.
func (r *Shells) TakeEndNotices(sessionID string) []string {
	return r.takeNotices(sessionID, "", false).texts
}

// notices are texts for the model, and the rows that a person sees of them.
// Lines that a command printed have no row, live either.
type notices struct {
	texts []string
	rows  []core.Notice
	wrote bool // an agent wrote one of them
}

func (n *notices) add(text string, row core.Notice) {
	n.texts, n.rows = append(n.texts, text), append(n.rows, row)
}

// entry is the transcript entry for notices that come within a turn.
//
//go:noinline
func (n notices) entry(at time.Time) TranscriptEntry {
	return TranscriptEntry{Role: model.RoleUser, Content: noticeMessage(n.texts), Timestamp: at, Shown: &core.Shown{Notices: n.rows}}
}

// showChannels tells the clients which messages of channels the model reads now.
func (e *EngineImpl) showChannels(cfg *Config, rows []core.Notice) {
	for i := range rows {
		if rows[i].Channel {
			e.emit(cfg, "channel.message", map[string]any{"text": rows[i].Text})
		}
	}
}

// waitingNotices are the rows of what was not taken yet, but for commands.
func (r *Shells) waitingNotices(sessionID string) (rows []core.Notice) {
	r.mu.Lock()
	if n := r.notes[sessionID]; n != nil {
		rows = append(rows, n.rows...)
	}
	r.mu.Unlock()
	return rows
}

// takeNotices takes them for turn, "" for none in particular.
func (r *Shells) takeNotices(sessionID, turn string, matches bool) notices {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ended, printed []*shell
	for _, sh := range r.shells {
		switch {
		case sh.info.SessionID != sessionID:
		case sh.info.EndedAt != nil && !sh.info.Notified:
			ended = append(ended, sh)
		case (matches || sh.info.EndedAt != nil) && sh.watch.has():
			printed = append(printed, sh)
		}
	}
	// Not by time: two can end, or start, within one tick of the clock.
	sort.Slice(ended, func(i, j int) bool { return ended[i].endedNo < ended[j].endedNo })
	sort.Slice(printed, func(i, j int) bool { return printed[i].startedNo < printed[j].startedNo })
	var out notices
	for _, sh := range printed {
		out.texts = append(out.texts, sh.watch.take(sh.info))
	}
	for _, sh := range ended {
		sh.info.Notified = true
		notice := ShellNotice(sh.info)
		if sh.overdue {
			notice = overdueNotice(sh.info)
		}
		if m := sh.watch.take(sh.info); m != "" {
			notice = m + "\n" + notice
		}
		row := core.ShellNotice
		if sh.call != nil {
			notice, row = callNotice(&sh.info, sh.call), core.CallNotice
		}
		shown := row(sh.info.Title(), sh.info.State == ShellKilled, sh.info.ExitCode)
		if sh.overdue {
			shown = core.Notice{Text: fmt.Sprintf("Background command %q reached its time limit", sh.info.Title()), State: "stopped"}
		}
		out.add(notice, shown)
	}
	if n := r.notes[sessionID]; n != nil {
		out.texts, out.rows = append(out.texts, n.texts...), append(out.rows, n.rows...)
	}
	r.readMessages(sessionID, turn, &out)
	delete(r.notes, sessionID)
	delete(r.agentNotes, sessionID)
	delete(r.sessionNotes, sessionID)
	return out
}

// Notify queues a notice for the session's next turn (a background agent
// that finished, say), delivered with the shells' notices.
func (r *Shells) Notify(sessionID, notice string, row ...core.Notice) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if row == nil {
		row = []core.Notice{core.NoticeFrom(notice)}
	}
	r.noteLocked(sessionID, notice, row[0])
}

func (r *Shells) noteLocked(sessionID, text string, row core.Notice) {
	if r.notes == nil {
		r.notes = map[string]*notices{}
	}
	if r.notes[sessionID] == nil {
		r.notes[sessionID] = &notices{}
	}
	r.notes[sessionID].add(text, row)
	r.wakeWaiting()
}

// wakeWaiting has every WaitAgents look whether its session has news. r.mu is
// held.
func (r *Shells) wakeWaiting() {
	if r.changed != nil {
		close(r.changed)
		r.changed = nil
	}
}

// NotifyWake is Notify for news worth a turn when the session is idle: another
// session's end or message.
func (r *Shells) NotifyWake(sessionID, notice string, row ...core.Notice) {
	if r == nil || sessionID == "" {
		return
	}
	r.Notify(sessionID, notice, row...)
	r.mu.Lock()
	if r.sessionNotes == nil {
		r.sessionNotes = map[string]bool{}
	}
	r.sessionNotes[sessionID] = r.notes[sessionID] != nil // else a turn has read it
	r.mu.Unlock()
	r.noticed(sessionID)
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
	r.agentEnded(sessionID, notice, core.NoticeFrom(notice))
}

// AgentGone records the end of an agent of which nobody is to hear.
func (r *Shells) AgentGone(sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.agents[sessionID]--; r.agents[sessionID] <= 0 {
		delete(r.agents, sessionID)
	}
	r.wakeWaiting()
}

func (r *Shells) agentEnded(sessionID, notice string, row core.Notice) {
	if r == nil || sessionID == "" {
		return
	}
	defer r.noticed(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.agentNotes == nil {
		r.agentNotes = map[string]int{}
	}
	r.agentNotes[sessionID]++
	if r.agents[sessionID] > 0 {
		r.agents[sessionID]--
	}
	if r.agents[sessionID] == 0 {
		delete(r.agents, sessionID)
	}
	r.noteLocked(sessionID, notice, row)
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

// Awaited counts what WaitAgents waits for: background agents, commands that
// went to the background at their time limit, and in print mode those that
// started there.
func (r *Shells) Awaited(sessionID string) int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n, _ := r.awaitedLocked(sessionID, "")
	return n
}

// awaitedLocked is Awaited, and whether there is something to tell the turn
// taskID already.
func (r *Shells) awaitedLocked(sessionID, taskID string) (n int, news bool) {
	n = r.agents[sessionID]
	news = r.notes[sessionID] != nil || len(r.messages[sessionID]) > 0
	if i := r.inboxAt(sessionID, taskID); i >= 0 {
		news = news || len(r.inboxes[sessionID][i].msgs) > 0
	}
	for _, sh := range r.shells {
		switch {
		case sh.info.SessionID != sessionID:
		case sh.info.EndedAt != nil:
			news = news || !sh.info.Notified
		case sh.awaited:
			n++
		}
	}
	return n, news
}

// WaitAgents blocks until one of the session's background agents, or of its
// commands that ran past their time limit, ends, or a message comes (true),
// or ctx is done (false). With none running it returns false at once, unless
// there is something to tell already (true).
func (r *Shells) WaitAgents(ctx context.Context, sessionID string) bool {
	return r.waitNews(ctx, sessionID, "")
}

// waitNews is WaitAgents for a turn, which a person's message ends too.
func (r *Shells) waitNews(ctx context.Context, sessionID, taskID string) bool {
	if r == nil {
		return false
	}
	for {
		r.mu.Lock()
		if n, news := r.awaitedLocked(sessionID, taskID); n == 0 || news {
			r.mu.Unlock()
			return news
		}
		if r.changed == nil {
			r.changed = make(chan struct{})
		}
		ch := r.changed
		r.mu.Unlock()
		select {
		case <-ch: // for any session: look whether it was this one's
		case <-ctx.Done():
			return false
		}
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

// RunningBackground counts running background shells in every session. The
// monitors of plugins are none of a person's work: another daemon starts them
// again.
func (r *Shells) RunningBackground() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, sh := range r.shells {
		if sh.info.Background && sh.info.State == ShellRunning && sh.info.Monitor == "" {
			n++
		}
	}
	return n
}

// Watched counts running background shells with notify_on, in every session:
// something is waiting for what they print.
func (r *Shells) Watched() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, sh := range r.shells {
		if sh.watch != nil && sh.info.State == ShellRunning {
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
//
// What a command or an agent printed cannot close the block: the tag's name
// is broken up inside it.
func noticeMessage(notices []string) string {
	body := breakTags(strings.Join(notices, "\n"))
	return "<task-notification>\n" + body + "\n</task-notification>"
}

// markNotified records that the agent already knows a shell ended.
func (r *Shells) markNotified(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sh, ok := r.shells[id]; ok {
		sh.info.Notified = true
		_ = sh.watch.take(sh.info) // read with the rest of the output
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
