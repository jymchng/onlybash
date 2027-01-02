package tui

// Where the output of "!" commands goes. One that ends while a turn runs joins
// that turn, which reads it at its next tool boundary, or else the next turn.
// What still waits when the person leaves a conversation is put into it there.
// Each output is read once, whatever way it takes.

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
)

// shellPost is an output for the model, until a turn has read it.
type shellPost struct {
	id, task string // of the post, and the turn that it went to; "" before
	done     shellDoneMsg
}

// leftShell is the output that waited in a conversation the person left.
type leftShell struct {
	session string
	ran     []shellDoneMsg
	posted  []shellPost // to a turn that may end without reading them
}

// shellNotKeptMsg says that n outputs did not get into the conversation left.
type shellNotKeptMsg struct {
	n   int
	err error
}

func (msg shellNotKeptMsg) say(m *model) string {
	return notKept(msg.n) + m.errText(msg.err, "")
}

func notKept(n int) string {
	return i18n.N(n, "The output of %d command did not get into the conversation you left. ", "The output of %d commands did not get into the conversation you left. ")
}

// holdWaiting has the next prompt or turn carry what no turn has read.
func (a *shellAid) holdWaiting() {
	for _, p := range a.waiting {
		a.hold(p.done)
	}
	a.waiting = nil
}

// read reports whether message id was an output, which the turn has now. It is
// on the screen since the command ended.
func (a *shellAid) read(id string) bool {
	for i, p := range a.waiting {
		if p.id != "" && p.id == id {
			a.waiting = append(a.waiting[:i:i], a.waiting[i+1:]...)
			return true
		}
	}
	return false
}

// leave takes out what waits: another conversation comes on the screen.
func (a *shellAid) leave(session string) {
	var posted, others []shellPost
	for _, p := range a.waiting {
		if p.id != "" {
			posted = append(posted, p)
		} else {
			others = append(others, p)
		}
	}
	a.waiting = others
	a.holdWaiting()
	if len(a.held)+len(posted) > 0 {
		a.left = append(a.left, leftShell{session, a.held, posted})
	}
	a.held, a.sending = nil, 0
}

// passShellOutput hands on what waits.
func (m *model) passShellOutput() tea.Cmd {
	a := m.shellAid
	if len(a.left) > 0 {
		left := a.left
		a.left = nil
		return tea.Batch(m.keepShellOutput(left), m.passShellOutput())
	}
	switch {
	case len(a.waiting) == 0:
		return nil
	case m.running:
		return m.postShellOutput()
	case m.notify.turnEnd != turnEndedWell: // stopped or failed: nothing goes on by itself
		a.holdWaiting()
		return nil
	case !m.mayStartTurn():
		return nil
	case len(m.queued) > 0:
		if _, _, command := m.slashLine(m.queued[0]); !command {
			a.holdWaiting() // it goes with the message
		}
		return nil
	}
	last := a.waiting[len(a.waiting)-1]
	a.waiting = a.waiting[:len(a.waiting)-1]
	a.holdWaiting()
	m.startTurn()
	return m.submit(shellTurnInput(last.done))
}

// postShellOutput hands each output once to the turn that runs. Whether it
// took them shows when it reads them or ends; the answer says no more.
func (m *model) postShellOutput() tea.Cmd {
	c, session, task := m.opts.Client, m.sessionID, m.taskID
	if c == nil || session == "" || task == "" || m.compacting {
		return nil
	}
	var posts []shellPost
	for i := range m.shellAid.waiting {
		if p := &m.shellAid.waiting[i]; p.task != task {
			p.id, p.task = m.nextPostID(), task
			posts = append(posts, *p)
		}
	}
	if len(posts) == 0 {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, p := range posts {
			_, _ = c.PostShellOutput(ctx, session, task, p.id, shellTurnInput(p.done))
		}
		return nil
	}
}

func (m *model) keepShellOutput(left []leftShell) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if n, err := m.putShellOutput(ctx, left); n > 0 {
			return shellNotKeptMsg{n, err}
		}
		return nil
	}
}

// putShellOutput puts what was left into its conversations and returns how
// much of it did not get there.
func (m *model) putShellOutput(ctx context.Context, left []leftShell) (lost int, why error) {
	for _, l := range left {
		all := l.posted
		for _, d := range l.ran {
			all = append(all[:len(all):len(all)], shellPost{done: d})
		}
		for i, p := range all {
			var err error
			switch {
			case m.opts.Client == nil:
				err = errs.Errorf("no API client configured")
			case l.session == "":
				err = errs.Errorf("nothing was said in it yet")
			default:
				err = m.opts.Client.KeepShellOutput(ctx, l.session, p.id, shellTurnInput(p.done))
			}
			if err != nil {
				lost, why = lost+len(all)-i, err
				break
			}
		}
	}
	return lost, why
}

// keepShellOnExit does it when the client exits. What the running turn was
// given stays there, also when it is stopped before it reads it. Without a session there is no conversation to come back to.
func keepShellOnExit(ctx context.Context, m *model, hungUp bool) {
	a := m.shellAid
	if m.shellRunning && m.shellCancel != nil {
		m.shellCancel() // the terminal's end does not reach it, in its own process group
	}
	if hungUp && m.shellRunning && m.shellCancel != nil {
		select {
		case <-a.over:
			a.live.close()
		case <-time.After(hangupWait):
		}
	}
	a.leave(m.sessionID)
	left := a.left
	a.left = nil
	if m.sessionID == "" {
		left = nil
	}
	if len(left) == 0 {
		return
	}
	wait := 10 * time.Second
	if hungUp {
		wait = hangupWait
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wait)
	defer cancel()
	if n, err := m.putShellOutput(ctx, left); n > 0 && !hungUp && m.opts.Err != nil {
		fmt.Fprintln(m.opts.Err, notKept(n)+m.errText(err, ""))
	}
}

// showShellBlock draws a command's output under its line, also when a turn has
// drawn more since: under a tool call of the agent it would pass for that one's.
func (m *model) showShellBlock(block string) {
	last, echo := len(m.history)-1, m.shellAid.echo
	if echo != "" && last >= 0 && m.history[last] != echo && m.opts.ScreenReader == "" { // printed lines stay as they are
		for i := last - 1; i >= 0; i-- {
			if m.history[i] == echo {
				m.history[i] += block
				return
			}
		}
	}
	m.history = append(m.history, block)
}
