package tui

// ↑ on the first row of the prompt takes back what waits, as in Claude Code:
// messages, one on each line, ahead of what is typed. A command comes back
// alone, into an empty prompt: joined with a message, it would take that as
// its arguments (/clear) and the message would be lost. What waits before a
// command stays there. "!" lines come back only when nothing else waits and
// the prompt is empty.
//
// A message that was handed to the running turn waits in the daemon. It comes
// back only once the daemon says that the turn has not read it and will not;
// until then nothing goes out of the queue, so that none is lost or sent twice.

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
)

// queueState is what the queue needs besides its texts.
type queueState struct {
	taking bool         // ↑ was pressed; the daemon has not answered yet
	asked  bool         // it was asked
	gray   []grayPrompt // sent, and the model has not started on them
	seq    int          // of the last post
}

type grayPrompt struct{ gray, read string } // the row as it is, and as it will be

// withdrawnMsg is the daemon's answer.
type withdrawnMsg struct {
	ids []string // what the turn will not read
	err error
}

// waitingItem is one entry of the queue. post is nil for one that waits here.
type waitingItem struct {
	text string
	post *postedMsg
}

// waitingItems are the entries in the order in which they were typed.
func (m *model) waitingItems() []waitingItem {
	posted := slices.Clone(m.posted)
	sort.SliceStable(posted, func(i, j int) bool { return posted[i].before < posted[j].before })
	out := make([]waitingItem, 0, len(posted)+len(m.queued))
	for i := 0; i <= len(m.queued); i++ {
		for len(posted) > 0 && (posted[0].before <= i || i == len(m.queued)) {
			p := posted[0]
			out, posted = append(out, waitingItem{p.text, &p}), posted[1:]
		}
		if i < len(m.queued) {
			out = append(out, waitingItem{text: m.queued[i]})
		}
	}
	return out
}

func isShellLine(text string) bool { return strings.HasPrefix(text, "!") }

func (m *model) takingBack() bool { return m.queueState != nil && m.queueState.taking }

func (m *model) queueMore() *queueState {
	if m.queueState == nil {
		m.queueState = &queueState{}
	}
	return m.queueState
}

// nextPostID names a message that goes to a running turn.
func (m *model) nextPostID() string {
	q := m.queueMore()
	q.seq++
	return fmt.Sprintf("msg_tui_%d_%d", time.Now().UnixNano(), q.seq)
}

// takeBack is ↑. It reports false when the key means something else.
func (m *model) takeBack() bool {
	if m.takingBack() {
		return true
	}
	if m.viewKey != "" || m.menuOpen || m.mentionOpen || m.shellMode || len(m.pasteHead) > 0 {
		return false
	}
	items := m.waitingItems()
	if len(items) == 0 {
		return false
	}
	if !slices.ContainsFunc(items, func(it waitingItem) bool { return !isShellLine(it.text) }) {
		if m.composedInput() != "" {
			return false
		}
		lines := make([]string, len(items))
		for i, it := range items {
			m.recordInput(it.text)
			lines[i] = strings.TrimSpace(it.text[1:])
		}
		m.queued = nil
		m.queuePlaceholder()
		m.enterShellMode()
		m.setComposed(strings.Join(lines, "\n"))
		m.input.CursorEnd()
		return true
	}
	m.queueMore().taking, m.queueState.asked = true, false
	return true // finishUpdate goes on
}

// takeFrom is the first of the items that come back now, len(items) for none.
func (m *model) takeFrom(items []waitingItem) int {
	command := func(text string) bool { _, _, ok := m.slashLine(text); return ok }
	draft := m.composedInput()
	if !m.shellMode && draft != "" && command(draft) {
		return len(items)
	}
	more := draft != "" // something that a command would be joined with
	for i := len(items) - 1; i >= 0; i-- {
		switch text := items[i].text; {
		case isShellLine(text):
		case command(text) && more:
			return i + 1
		case command(text):
			return i
		default:
			more = true
		}
	}
	return 0
}

// goOnTakingBack asks the daemon for the messages it holds, once it has
// answered for each that it got them: one still on its way could arrive after
// the question.
func (m *model) goOnTakingBack() tea.Cmd {
	if !m.takingBack() || m.queueState.asked {
		return nil
	}
	if len(m.posted) == 0 {
		m.takenBack(withdrawnMsg{})
		return nil
	}
	for _, p := range m.posted {
		if !p.arrived {
			return nil
		}
	}
	var ids []string
	items := m.waitingItems()
	for _, it := range items[m.takeFrom(items):] {
		if it.post != nil {
			ids = append(ids, it.post.id)
		}
	}
	if len(ids) == 0 {
		m.takenBack(withdrawnMsg{})
		return nil
	}
	m.queueState.asked = true
	c, session := m.opts.Client, m.sessionID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		got, err := c.WithdrawMessages(ctx, session, ids)
		return withdrawnMsg{ids: got, err: err}
	}
}

// takenBack puts into the prompt what came back.
func (m *model) takenBack(msg withdrawnMsg) {
	if !m.takingBack() {
		return
	}
	m.queueState.taking = false
	var lines, queued []string
	var posted []postedMsg
	items := m.waitingItems()
	from, read := m.takeFrom(items), false
	for i, it := range items {
		switch p := it.post; {
		// Once the turn is over it reads nothing more.
		case p != nil && m.running && !slices.Contains(msg.ids, p.id):
			p.before, read = len(queued), read || i >= from
			posted = append(posted, *p)
		case i < from || p == nil && isShellLine(it.text):
			queued = append(queued, it.text)
		default:
			m.recordInput(it.text)
			lines = append(lines, it.text)
		}
	}
	m.queued, m.posted = queued, posted
	m.queuePlaceholder()
	switch {
	case msg.err != nil && read:
		m.toast = i18n.T("Not taken back: ") + m.errText(msg.err, "")
		m.toastUntil = time.Now().Add(4 * time.Second)
	case from == len(items) && len(items) > 0:
		m.toast, m.toastUntil = i18n.T("A command comes back into an empty prompt"), time.Now().Add(4*time.Second)
	case read:
		m.toast, m.toastUntil = i18n.T("The turn has read it already"), time.Now().Add(4*time.Second)
	}
	if len(lines) == 0 {
		return
	}
	if draft := m.composedInput(); draft != "" {
		if m.shellMode { // typed meanwhile: it stays a command, for ↑
			m.recordInput("!" + draft)
			m.leaveShellMode()
		} else {
			lines = append(lines, draft)
		}
	}
	m.setComposed(strings.Join(lines, "\n"))
	m.input.CursorEnd()
}

// addSent is addPrompt for one that is on its way to the model: gray until
// the model starts on it.
func (m *model) addSent(text string) {
	n := len(m.history)
	m.addPrompt(text)
	if m.opts.Plain || len(m.history) != n+1 {
		return
	}
	read := m.history[n]
	if m.history[n] = renderUserTurn(&m.opts, wrapPrompt(text, flowWidth), true); m.history[n] != read {
		m.queueMore().gray = append(m.queueState.gray, grayPrompt{m.history[n], read})
	}
}

// modelStarted gives the prompts that were sent their colour.
func (m *model) modelStarted() {
	if m.queueState == nil {
		return
	}
	for _, g := range m.queueState.gray {
		for i := len(m.history) - 1; i >= 0; i-- {
			if m.history[i] == g.gray {
				m.history[i] = g.read
				break
			}
		}
	}
	m.queueState.gray = nil
}
