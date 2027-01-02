package tui

// A "!" command while it runs: its newest lines and its time under its line,
// and ctrl+b, which hands it to the daemon as a background shell of the
// conversation, as in Claude Code 2.1.355 (research/claude-code-agent-ux/
// interaction-map.md). The command runs in a process of its own
// (internal/ownshell), so it changes hands without noticing.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/ownshell"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/shell"
)

const (
	// shellHintAfter is when ctrl+b is offered: most commands are over by then.
	shellHintAfter = 2 * time.Second
	// shellMoveWait is for the daemon's answer, which may have to start first.
	shellMoveWait = 15 * time.Second
)

// liveShell is one run of a "!" command.
type liveShell struct {
	command, sh, dir string

	began    time.Time
	mayMove  bool // there is a daemon here that can have it
	out      liveOutput
	stopping context.Context
	stop     context.CancelFunc
	moved    context.Context // done when the daemon has it
	leave    context.CancelFunc

	mu  sync.Mutex
	own *ownshell.Run // nil before it runs, and when it is a child of this process

	// Only the model's goroutine reads and writes these.
	moving bool
	done   *shellDoneMsg // it ended while it was moving
}

// liveOutput is what a command wrote: the two outputs whole, and the end of
// both as they came.
type liveOutput struct {
	mu             sync.Mutex
	stdout, stderr bytes.Buffer
	tail           []byte
	lines          int // that ended
}

const liveKept = 8 << 10

type liveWriter struct {
	o  *liveOutput
	to *bytes.Buffer
}

func (w liveWriter) Write(p []byte) (int, error) {
	o := w.o
	o.mu.Lock()
	defer o.mu.Unlock()
	o.lines += bytes.Count(p, []byte("\n"))
	o.tail = append(o.tail, p[max(0, len(p)-liveKept):]...)
	if n := len(o.tail) - liveKept; n > liveKept {
		o.tail = append(o.tail[:0], o.tail[n:]...)
	}
	return w.to.Write(p)
}

func (o *liveOutput) writers() (stdout, stderr io.Writer) {
	return liveWriter{o, &o.stdout}, liveWriter{o, &o.stderr}
}

// last are the newest lines, at most n, and how many came before them.
func (o *liveOutput) last(n int) (lines []string, before int) {
	o.mu.Lock()
	tail, all := string(o.tail), o.lines
	o.mu.Unlock()
	if tail == "" {
		return nil, 0
	}
	if !strings.HasSuffix(tail, "\n") {
		all++
	}
	lines = strings.Split(strings.TrimSuffix(tail, "\n"), "\n")
	lines = lines[max(0, len(lines)-n):]
	return lines, max(0, all-len(lines))
}

func (m *model) newLiveShell(command string) *liveShell {
	l := &liveShell{command: command, sh: userShell(m.opts.screen().DefaultShell), dir: m.shellDir(), began: time.Now()}
	l.mayMove = m.opts.Client != nil && !m.opts.RemoteServer && !envvar.Truthy("ONLYBASH_DISABLE_BACKGROUND_TASKS")
	l.stopping, l.stop = context.WithCancel(context.Background())
	l.moved, l.leave = context.WithCancel(context.Background())
	return l
}

// run runs the command to its end; nil when the daemon took it over.
func (l *liveShell) run() tea.Msg {
	done := shellDoneMsg{command: l.command, live: l}
	if why := shell.RefusesFolder(l.sh, l.dir); why != "" {
		done.err = errors.New(why)
		return done
	}
	env := envvar.WithoutTelemetry(os.Environ())
	if s := config.FlagSettings(); s != nil && len(s.Env) > 0 {
		for name, value := range s.Env {
			env = append(env, name+"="+value)
		}
	}
	stdout, stderr := l.out.writers()
	end, err := ownshell.End{}, error(nil)
	if own := l.start(env); own != nil {
		defer l.stopsWith(own)()
		if end, err = own.Follow(l.moved, stdout, stderr); l.moved.Err() != nil {
			return nil
		}
	} else {
		end = ownshell.Exec(l.sh, l.command, l.dir, env, stdout, stderr, l.stopping.Done())
	}
	l.out.mu.Lock()
	defer l.out.mu.Unlock()
	done.stdout, done.stderr = l.out.stdout.String(), l.out.stderr.String()
	done.exitCode, done.stopped, done.err = end.Code, end.Stopped, err
	if end.Error != "" {
		done.err = errors.New(end.Error)
	}
	return done
}

// start gives the command a process of its own. Without one (a full disk) it
// runs as a child of this one and cannot be moved.
func (l *liveShell) start(env []string) *ownshell.Run {
	if !l.mayMove {
		return nil
	}
	own, err := ownshell.Start(config.Home(), l.sh, l.command, l.dir, env)
	if err != nil {
		return nil
	}
	l.mu.Lock()
	l.own = own
	l.mu.Unlock()
	return own
}

// stopsWith stops own when the person does, until the function it returns is
// called.
func (l *liveShell) stopsWith(own *ownshell.Run) func() {
	over := make(chan struct{})
	go func() {
		select {
		case <-l.stopping.Done():
			own.Stop()
		case <-over:
		}
	}()
	return func() { close(over) }
}

func (l *liveShell) process() *ownshell.Run {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.own
}

// close is for after the end.
func (l *liveShell) close() {
	l.stop()
	l.leave()
	if own := l.process(); own != nil {
		own.Close()
	}
}

// liveShellBlock stands under the line of the command that runs.
func (m *model) liveShellBlock() string {
	l, dim := m.shellAid.live, m.styles.dim
	if l == nil {
		return "  " + dim.Render("⎿  "+i18n.T("Running…")) + "\n"
	}
	ran := time.Since(l.began)
	lines, before := l.out.last(liveTailRows)
	if m.opts.ScreenReader != "" { // it would be read out again each second
		lines, ran = nil, 0
	}
	took := ""
	if ran >= time.Second {
		took = "(" + shortDuration(ran) + ")"
	}
	var rows []string
	for _, line := range lines {
		rows = append(rows, fitWidth(plainLine(line), max(1, m.contentWidth()-6)))
	}
	switch {
	case len(rows) == 0:
		rows = []string{strings.TrimSpace(i18n.T("Running…") + " " + took)}
	case before > 0:
		rows = append(rows, strings.TrimSpace(i18n.N(before, "… +%d line", "… +%d lines")+" "+took))
	case took != "":
		rows = append(rows, took)
	}
	if m.canMoveShell() && time.Since(l.began) >= shellHintAfter {
		rows = append(rows, ctrlBHint())
	}
	var b textBuilder
	for i, row := range rows {
		prefix := "     "
		if i == 0 {
			prefix = "  ⎿  "
		}
		b.WriteString(layoutText(dim.Render(prefix+row)+"\n", m.contentWidth()))
	}
	return b.String()
}

// plainLine is a line of output as a terminal would show it in the end: without
// colours, and a progress line in its last state.
func plainLine(s string) string {
	s = strings.TrimRight(stripANSI(s), "\r")
	return s[strings.LastIndexByte(s, '\r')+1:]
}

// canMoveShell reports a "!" command that ctrl+b can hand to the daemon.
func (m *model) canMoveShell() bool {
	l := m.shellAid.live
	return m.shellRunning && l != nil && !l.moving && !m.shellAid.cut && l.process() != nil && (m.sessionID != "" || !m.running)
}

// allToBackground is ctrl+b: what the turn waits on, and the "!" command.
func (m *model) allToBackground() tea.Cmd {
	var turn, own tea.Cmd
	if m.commandRuns() {
		turn = m.backgroundNow()
	}
	if m.canMoveShell() {
		own = m.moveShell()
	}
	return tea.Batch(turn, own)
}

// shellMovedMsg says that the daemon has the command, as shell id of session,
// or why not.
type shellMovedMsg struct {
	live        *liveShell
	from        string // the session it was asked for; "" when it had to be made
	session, id string
	err         error
}

// moveShell hands the "!" command that runs to the daemon. Until the answer is
// there it is still this terminal's.
func (m *model) moveShell() tea.Cmd {
	l, c := m.shellAid.live, m.opts.Client
	own, session, agent, modelFrom := l.process(), m.sessionID, m.opts.AgentID, m.modelFrom
	l.moving = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), shellMoveWait)
		defer cancel()
		out := shellMovedMsg{live: l, from: session, session: session, id: runtime.OwnShellID(own.ID)}
		if session == "" {
			// Nothing was said yet: the conversation begins with the command.
			if modelFrom != "" {
				out.session, out.err = sessionWithModel(ctx, c, agent, modelFrom)
			}
			if out.err == nil && out.session == "" {
				ws, _ := os.Getwd()
				made, err := c.CreateProjectSession(ctx, agent, ws)
				if out.err = err; err == nil {
					out.session = made.ID
				}
			}
			if out.err != nil {
				return out
			}
		}
		if out.err = own.Offer(); out.err != nil {
			return out
		}
		_, out.err = c.TakeOwnCommand(ctx, out.session, own.ID)
		// Who holds the command counts, not the answer, which can get lost.
		if out.err != nil && own.Retake() {
			if session == "" {
				_ = c.DeleteSession(context.WithoutCancel(ctx), out.session)
			}
			return out
		}
		out.err = nil
		l.leave()
		return out
	}
}

// shellMoved goes on after moveShell.
func (m *model) shellMoved(msg shellMovedMsg) tea.Cmd {
	l := msg.live
	l.moving = false
	if msg.err != nil {
		m.history = append(m.history, m.errorLine(i18n.T("The command could not be moved to the background. ")+m.errText(msg.err, "")))
		if l.done != nil {
			return m.finishShell(*l.done)
		}
		return nil
	}
	if l != m.shellAid.live || msg.from != m.sessionID && m.sessionID != msg.session {
		return nil // another conversation is on the screen; the command is in its own
	}
	if m.sessionID == "" {
		m.sessionID, m.shellAid.made = msg.session, msg.session
	}
	stopped := !m.shellRunning
	m.shellRunning, m.shellCancel = false, nil
	if stopped { // while it changed hands
		return m.killShell(msg.id)
	}
	d := shellDoneMsg{command: l.command, stdout: movedText(msg.id)}
	input := shellTurnInput(d)
	m.showShellBlock(shellBlock(&m.opts, d, input, flowWidth))
	if m.running || m.compacting {
		m.shellAid.waiting = append(m.shellAid.waiting, shellPost{done: d})
	} else {
		m.shellAid.hold(d) // nothing answers it, as in Claude Code: the next prompt has it
	}
	return tea.Batch(m.pollShells(), m.scheduleShellPoll())
}

// movedText is what stands for the output, for the person and the model.
func movedText(id string) string {
	return fmt.Sprintf("Command was manually backgrounded by user with ID: %s. You will be told when it ends; read its output with shell_output.", id)
}
