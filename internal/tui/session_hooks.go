package tui

// What this terminal tells the daemon for the SessionStart, SessionEnd and
// Notification hooks (card #263), which the daemon runs. SessionStart runs
// with the first prompt: a session is made with it, and an opened one costs
// nothing until it is used. So SessionEnd is said only of a conversation this
// terminal sent a prompt in.

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	// sessionStartKey is the server's SessionStartKey.
	sessionStartKey = "session_start"

	// endWait bounds the wait for SessionEnd hooks, which the daemon stops
	// after a minute at most unless the person set a longer limit.
	endWait = 70 * time.Second
	// hangupWait is what a closed terminal leaves: enough to say it.
	hangupWait = 3 * time.Second

	// Claude Code's delays before a notification.
	permissionNoticeAfter = 6 * time.Second
	idleNoticeAfter       = 60 * time.Second
)

// startMetadata adds how the conversation starts to a first prompt's metadata.
func startMetadata(md map[string]string, source string) map[string]string {
	if source == "" {
		return md
	}
	if md == nil {
		md = map[string]string{}
	}
	md[sessionStartKey] = source
	return md
}

// sessionEndedMsg is what a left conversation's SessionEnd hooks had to say.
type sessionEndedMsg struct{ messages []string }

// endConversation says that this terminal leaves its conversation. The next
// prompt waits for the hooks, as in Claude Code.
func (m *model) endConversation(reason string) tea.Cmd {
	used := m.used
	m.used = false
	if !used || m.opts.Attached || m.opts.Client == nil {
		return nil
	}
	c, session, task, done := m.opts.Client, m.sessionID, m.taskOf(), make(chan struct{})
	m.ending = done
	return func() tea.Msg {
		defer close(done)
		ctx, cancel := context.WithTimeout(context.Background(), endWait)
		defer cancel()
		return sessionEndedMsg{endSession(ctx, c, session, task, reason)}
	}
}

// taskOf is a turn of the conversation, to find a session not known yet.
func (m *model) taskOf() string {
	if n := len(m.rootTasks); n > 0 {
		return m.rootTasks[n-1]
	}
	return m.taskID
}

//go:noinline
func waitEnded(ctx context.Context, ending <-chan struct{}) {
	if ending == nil {
		return
	}
	select {
	case <-ending:
	case <-ctx.Done():
	}
}

// endSession has the SessionEnd hooks run and returns what they had to say.
// An older server, or a session that is gone, has none.
func endSession(ctx context.Context, c *client.Client, session, task, reason string) []string {
	for by := time.Now().Add(3 * time.Second); session == ""; {
		if task == "" {
			return nil
		}
		t, err := c.GetTask(ctx, task)
		if err != nil {
			return nil
		}
		if session = t.SessionID; session == "" {
			if t.State == "" || t.State.Terminal() || time.Now().After(by) {
				return nil // it never got one
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	res, err := c.SessionHook(ctx, session, hooks.SessionEnd, reason, "")
	switch {
	case err == nil:
		return res.Messages
	case client.IsNotFound(err):
		return nil
	case ctx.Err() != nil:
		return []string{"SessionEnd hooks still run; not waited for any longer"}
	}
	return []string{"SessionEnd hooks: " + err.Error()}
}

// EndSession is endSession for a command that is about to exit: it says on w
// when the hooks take a while, and what they had to say. A cancelled ctx ends
// the wait; when it was over before, a daemon that does not answer is not
// waited for. It reports whether the hooks are over: until then the session must
// stay.
func EndSession(ctx context.Context, c *client.Client, session, task, reason string, wait time.Duration, w io.Writer) bool {
	if w == nil {
		w = os.Stderr
	}
	end, cancel := context.WithTimeout(context.WithoutCancel(ctx), wait)
	defer cancel()
	if ctx.Err() == nil {
		defer context.AfterFunc(ctx, cancel)()
	} else if !answers(end, c) {
		fmt.Fprintln(w, "onlybash: the daemon does not answer; SessionEnd hooks were not run")
		return false
	}
	slow := time.AfterFunc(2*time.Second, func() { fmt.Fprintln(w, "onlybash: running the SessionEnd hooks…") })
	messages := endSession(end, c, session, task, reason)
	slow.Stop()
	for _, msg := range messages {
		fmt.Fprintln(w, "onlybash: "+termtext.Printable(msg))
	}
	return end.Err() == nil
}

// answers reports whether the daemon is there and not stuck.
func answers(ctx context.Context, c *client.Client) bool {
	ctx, cancel := context.WithTimeout(client.WithoutRecovery(ctx), 2*time.Second)
	defer cancel()
	_, err := c.Health(ctx)
	return err == nil
}

// endPrinted ends a print-mode run's session after its turns: what is left of
// them is stopped when the command was, and --no-session-persistence keeps
// nothing.
func endPrinted(ctx context.Context, o *Options, session string, turns ...string) {
	if len(turns) == 0 {
		return
	}
	stopPrinted(ctx, o, turns...)
	last := turns[len(turns)-1]
	over := true
	if !o.Attached && !o.SetupOnly {
		over = EndSession(ctx, o.Client, session, last, "other", endWait, o.Err)
	}
	if !o.PrintResult || !o.NoPersistence {
		return
	}
	if !over {
		fmt.Fprintln(errOut(o), "warning: --no-session-persistence: the session may not be deleted")
		return
	}
	forgetRun(o, session, last)
}

// endOnExit ends the conversation on screen when the client exits.
func endOnExit(ctx context.Context, m *model, signalled, hungUp bool) {
	if m.opts.Client == nil {
		return
	}
	wait := endWait
	if hungUp {
		wait = hangupWait
	}
	if m.ending != nil { // /clear just before
		ectx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hangupWait)
		waitEnded(ectx, m.ending)
		cancel()
	}
	if !m.used || m.opts.Attached || m.backgrounded != nil || m.moved != nil && !m.moved.Resumed {
		return
	}
	reason := "prompt_input_exit"
	if signalled {
		reason = "other"
	} else if m.moved != nil {
		reason = "resume"
	}
	EndSession(ctx, m.opts.Client, m.sessionID, m.taskOf(), reason, wait, m.opts.Err)
}

// watchSignals notes the signals that end the client. A closed terminal
// (SIGHUP) stops it like the others; by default it would die at once.
func watchSignals(ctx context.Context) (_ context.Context, signalled, hungUp *atomic.Bool, stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	signalled, hungUp = new(atomic.Bool), new(atomic.Bool)
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, syscall.SIGHUP, syscall.SIGTERM)
	go func() {
		for {
			select {
			case s := <-ch:
				signalled.Store(true)
				if s == syscall.SIGHUP {
					hungUp.Store(true)
					cancel()
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	// Kept until the end: a second hangup must not cut the hooks' wait short.
	return ctx, signalled, hungUp, func() { signal.Stop(ch); cancel() }
}

// hookNoticeMsg asks, after a delay, whether Notification hooks are due.
type hookNoticeMsg struct {
	kind  string
	asked string // the question's approval ID
	turn  int
	conv  int
	since time.Time
}

// hookNotice plans the Notification hooks for what an update changed. They
// run whatever preferredNotifChannel says, as in Claude Code.
func (m *model) hookNotice(before *model) tea.Cmd {
	if m.opts.Client == nil {
		return nil
	}
	now := time.Now()
	if q := m.question; q != nil && (before.question == nil || before.question.approvalID != q.approvalID) {
		return hookNoticeIn(permissionNoticeAfter, hookNoticeMsg{kind: "permission_prompt", asked: q.approvalID, conv: m.conv, since: now})
	}
	if before.atWork() && !m.atWork() && m.notify.turnEnd != turnStopped {
		return hookNoticeIn(idleNoticeAfter, hookNoticeMsg{kind: "idle_prompt", turn: m.turn, conv: m.conv, since: now})
	}
	return nil
}

//go:noinline
func hookNoticeIn(d time.Duration, msg hookNoticeMsg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

func (m *model) sendHookNotice(msg hookNoticeMsg) tea.Cmd {
	if msg.conv != m.conv || m.sessionID == "" {
		return nil
	}
	text := "OnlyBash is waiting for your input"
	switch msg.kind {
	case "permission_prompt":
		if m.question == nil || m.question.approvalID != msg.asked {
			return nil
		}
		if left := permissionNoticeAfter - time.Since(m.notify.lastKey); left > 0 && m.notify.lastKey.After(msg.since) {
			return hookNoticeIn(left, msg) // each key puts it off
		}
		text = "OnlyBash needs your answer"
		if qs := m.question.questions; len(qs) > 0 && qs[0].Kind == core.QuestionPermission {
			text = "OnlyBash needs your permission"
		} else if len(qs) > 0 && qs[0].Kind == core.QuestionServer {
			msg.kind, text = "elicitation_dialog", "An MCP server needs your input"
			if qs[0].URL != "" {
				msg.kind = "elicitation_url_dialog"
			}
		}
	case "idle_prompt":
		if msg.turn != m.turn || m.atWork() || m.notify.lastKey.After(msg.since) {
			return nil
		}
	}
	return m.runSessionHook(m.sessionID, hooks.Notification, msg.kind, text)
}

// runSessionHook has the daemon run the hooks of something that happened.
//
//go:noinline
func (m *model) runSessionHook(session, event, kind, text string) tea.Cmd {
	c, out := m.opts.Client, m.opts.Out
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if res, err := c.SessionHook(ctx, session, event, kind, text); err == nil { // it runs on without us
			writeSequence(out, res.TerminalSequence)
		}
		return nil
	}
}

// hookSequence writes what a hook of the turn has for the terminal, once: not
// again when a conversation is opened later and its events are read again.
func (m *model) hookSequence(ev *core.Event) tea.Cmd {
	seq, _ := ev.Data["terminal_sequence"].(string)
	if seq == "" || m.opts.Client == nil || time.Since(ev.At) > 10*time.Second {
		return nil
	}
	out := m.opts.Out
	return func() tea.Msg {
		writeSequence(out, seq)
		return nil
	}
}

// writeSequence checks a hook's sequence again, and sends it past tmux or GNU
// screen, in one write so that it cannot split a frame.
func writeSequence(out io.Writer, seq string) {
	text := ""
	for _, s := range hooks.TerminalSequence(seq) {
		switch {
		case s == "\a":
		case os.Getenv("TMUX") != "":
			s = throughTmux(s)
		case os.Getenv("STY") != "": // an ST in it would end screen's own
			s = "\x1bP" + strings.Replace(s, "\x1b\\", "\a", 1) + "\x1b\\"
		}
		text += s
	}
	if text != "" {
		_, _ = io.WriteString(out, text)
	}
}

// folderHook tells the DirectoryAdded hooks of a folder that is in none of
// those there were. Before the first prompt there is no conversation to have
// hooks.
func (m *model) folderHook(dir string, had []string) tea.Cmd {
	if m.opts.Client == nil || m.sessionID == "" {
		return nil
	}
	for _, d := range had {
		if rel, err := filepath.Rel(d, dir); err == nil && filepath.IsLocal(rel) {
			return nil
		}
	}
	return m.runSessionHook(m.sessionID, hooks.DirectoryAdded, "slash_command", dir)
}

// hubNotices are the notifications for sessions that changed while the
// agents view is open.
func (m *model) hubNotices(before, after []hubSession) tea.Cmd {
	was := make(map[string]core.TaskState, len(before))
	for _, s := range before {
		was[s.SessionID] = s.State
	}
	var cmds []tea.Cmd
	for _, s := range after {
		old, known := was[s.SessionID]
		if !known || s.Host != "" || s.Current || old == "" || old.Terminal() || old == s.State {
			continue
		}
		name := firstNonEmptyStr(s.Title, s.Name, s.SessionID)
		switch {
		case s.State == core.TaskWaitingApproval:
			cmds = append(cmds, m.runSessionHook(s.SessionID, hooks.Notification, "agent_needs_input", name+" needs your input"))
		case s.State.Terminal():
			cmds = append(cmds, m.runSessionHook(s.SessionID, hooks.Notification, "agent_completed", name+" finished"))
		}
	}
	return tea.Batch(cmds...)
}
