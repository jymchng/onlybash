package tui

// A conversation on one of the settings' hosts (onlybash attach box:demo).

import (
	"errors"
	"net/http"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// host is the host the conversation runs on, "" for one on this computer or
// on a server given with --server.
func (m *model) host() string {
	if m.opts.Client == nil {
		return ""
	}
	return m.opts.Client.RemoteHost()
}

// refuseShell answers "! command" in a conversation on a host. A shell of this
// computer would run it in another folder than the one the screen shows, and
// the model would take the output for the host's.
func (m *model) refuseShell(command, host string) tea.Cmd {
	m.sessionReply("!"+command, i18n.F("Not run: this conversation works on %[1]s, and ! runs commands on this computer. Ask for the command in a prompt: the agent runs it on %[1]s. For one on this computer use another terminal.", host), true)
	return func() tea.Msg { return advanceQueue{} }
}

// hostErrText is errText for a conversation on host; "" leaves the error to
// the texts for any server.
func hostErrText(err error, host, retry string) string {
	check := " " + i18n.F("Check it: onlybash remote test %s", host)
	var api *client.APIError
	switch {
	case !errors.As(err, &api):
		return ""
	case api.Code == "remote_host": // the daemon here could not reach it
		return i18n.F("%s does not answer (%s). What runs there goes on. ", host, api.Message) + retry + check
	case api.Status == http.StatusUnauthorized:
		return i18n.F("%[1]s refused the token. Give it the right one: onlybash remote login %[1]s", host)
	}
	return ""
}

// hostWait is a host that has stopped to answer during a turn.
type hostWait struct {
	since time.Time
	what  waitFor
}

// waitFor is what has got no answer, and what becomes of it.
type waitFor string

var (
	waitTurn   = waitFor(i18n.Mark("The turn goes on there, and this terminal shows it when the connection is back. Esc stops waiting."))
	waitPrompt = waitFor(i18n.Mark("Your prompt is sent again until it answers; it runs once. Esc gives it up."))
	waitAnswer = waitFor(i18n.Mark("Your answer is sent again until it arrives; it counts once. Esc stops the turn."))
)

// hostSilentMsg reports a prompt that got no answer: it may have arrived.
type hostSilentMsg struct {
	turn int
	err  error
	send func() tea.Msg
}

// hostRetryPause is the wait before attempt n to reach a host again.
func hostRetryPause(n int) time.Duration {
	return min(250*time.Millisecond<<min(n-1, 10), 10*time.Second)
}

// submitKey names a prompt for a host, so that it can be sent again until an
// answer comes and starts one turn; "" on this computer.
func (m *model) submitKey() string {
	if m.host() == "" {
		return ""
	}
	return core.NewID("prompt_")
}

// sendToHost is send, with a prompt that a host did not answer told apart from
// one that it refused.
func (m *model) sendToHost(send func() tea.Msg) tea.Cmd {
	if m.host() == "" {
		return send
	}
	turn := m.turn
	return func() tea.Msg {
		switch msg := send().(type) {
		case turnErrMsg:
			if client.Unanswered(msg.err) {
				return hostSilentMsg{turn: turn, err: msg.err, send: send}
			}
			return msg
		case turnStartedMsg:
			msg.sent = turn + 1
			return msg
		default:
			return msg
		}
	}
}

// hostSilent sends the prompt again, for as long as the person waits.
func (m *model) hostSilent(msg hostSilentMsg) tea.Cmd {
	if !m.running || msg.turn != m.turn {
		return nil // given up with esc, which said what that means
	}
	m.reconnects++
	m.showHostWait(msg.err, waitPrompt)
	pause, again := hostRetryPause(m.reconnects), m.sendToHost(msg.send)
	return func() tea.Msg {
		time.Sleep(pause)
		return again()
	}
}

// startedLate stops a turn whose prompt arrived after the person gave it up.
func (m *model) startedLate(msg turnStartedMsg) (tea.Cmd, bool) {
	if msg.sent == 0 || m.running && msg.sent == m.turn+1 {
		return nil, false
	}
	return m.interruptTask(msg.taskID), true
}

// showHostWait keeps one row that says since when the host is silent, and
// what becomes of the turn.
func (m *model) showHostWait(err error, what waitFor) {
	if m.aside.wait == nil {
		m.aside.wait = &hostWait{since: time.Now()}
		if what == waitPrompt {
			m.aside.wait.since = m.started
		}
	}
	m.aside.wait.what = what
	why := ""
	var api *client.APIError
	// "read unix @->/home/…/gpu.sock: connection reset" and "context canceled"
	// say nothing more.
	if errors.As(err, &api) && api.Code == "remote_host" && !strings.Contains(api.Message, ".sock") && !strings.Contains(api.Message, "context ") {
		why = " (" + termtext.Printable(api.Message) + ")"
	}
	text := i18n.F("%s does not answer%s. %s", m.host(), why, i18n.Look(string(what)))
	if d := time.Since(m.aside.wait.since).Round(time.Second); d > 0 {
		text = i18n.F("%s has not answered for %s%s. %s", m.host(), d, why, i18n.Look(string(what)))
	}
	m.showReconnectRow(m.styles.dim.Render(wrapPrompt(text, flowWidth)) + "\n\n")
}

// leaveHostWait says what esc leaves open while the host is silent.
func (m *model) leaveHostWait() {
	if w := m.aside.wait; w != nil && w.what == waitPrompt {
		m.history = append(m.history, m.noticeLine(i18n.F("The prompt may have reached %s all the same. Look at the conversation before you send it again: onlybash attach %s", m.host(), m.host()+":"+m.sessionID)))
	}
	m.aside.wait = nil
}

// answerArrived removes the row about an answer without one.
func (m *model) answerArrived() {
	if w := m.aside.wait; w != nil && w.what == waitAnswer {
		m.clearReconnect()
		m.aside.wait = nil
	}
}

// streamCut reports an event stream that broke off, and not one that the host
// refuses, such as for a turn that it does not have.
func streamCut(err error) bool {
	var api *client.APIError
	var gone *client.GoneError
	return client.Unanswered(err) || !errors.As(err, &api) && !errors.As(err, &gone)
}
