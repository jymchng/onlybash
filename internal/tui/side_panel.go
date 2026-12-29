package tui

// The sheet of /btw: the side question, its answer, and the ones before. None
// of it joins the conversation.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	sideSeen = 5  // earlier questions listed above the answer
	sideTold = 20 // earlier exchanges the model is told of
)

var (
	sideHint   = i18n.Mark("space to close · ↑/↓ to scroll · c to copy · f to fork")
	sideHints  = i18n.Mark(" · [ ] for earlier ones · x to clear them")
	sideAsking = i18n.Mark("Answering… · esc to stop")
)

// sideExchange is one question of /btw. answer and err are empty while it is
// asked, which stop ends.
type sideExchange struct {
	question, answer, err string
	stop                  context.CancelFunc
}

func (x *sideExchange) done() bool { return x.answer != "" || x.err != "" }

// openSide opens the sheet at the newest exchange.
func (m *model) openSide() {
	m.info = &infoSheet{tabs: []string{i18n.Mark("Side question")}, side: true}
	m.aside.at = len(m.aside.asked) - 1
	m.menuOpen, m.mentionOpen = false, false
}

// btwCommand runs /btw [question]. Without a question it shows the last one
// again.
func (m *model) btwCommand(question string) tea.Cmd {
	question = strings.TrimSpace(question)
	if a := m.aside; a.askedIn != m.conv { // after /clear or /resume
		a.asked, a.askedIn = nil, m.conv
	}
	switch {
	case question == "" && len(m.aside.asked) > 0:
		m.openSide()
		return nil
	case question == "":
		m.sessionReply("/btw", i18n.T("Usage: /btw <question>. It is asked aside and does not join the conversation."), true)
		return nil
	case m.opts.Plain || m.opts.ScreenReader != "": // no sheet: the answer is read where it stands
		return m.sideQuestion("/btw "+question, question)
	case m.opts.Client == nil:
		m.sessionReply("/btw "+question, i18n.T("No server to ask."), true)
		return nil
	}
	ctx, stop := context.WithTimeout(context.Background(), client.AsideWait)
	x := &sideExchange{question: question, stop: stop}
	ask := m.answerAside(ctx, withEarlier(m.aside.asked, question))
	m.aside.asked = append(m.aside.asked, x)
	m.openSide()
	return func() tea.Msg {
		defer stop()
		text, err := ask()
		return sideAnswerMsg{to: x, text: text, err: err}
	}
}

// withEarlier is a question with the ones before it, so it can refer to them.
func withEarlier(asked []*sideExchange, question string) string {
	var b strings.Builder
	for _, x := range asked[max(0, len(asked)-sideTold):] {
		if x.answer != "" {
			fmt.Fprintf(&b, "Question: %s\nAnswer: %s\n\n", x.question, x.answer)
		}
	}
	if b.Len() == 0 {
		return question
	}
	return "Side questions from before, with your answers:\n\n" + b.String() + "The question now: " + question
}

// sideAnswered keeps an answer. One that was stopped is gone already.
func (m *model) sideAnswered(msg sideAnswerMsg) {
	if !slices.Contains(m.aside.asked, msg.to) {
		return
	}
	if msg.to.answer = msg.text; msg.err != nil {
		msg.to.err = m.errText(msg.err, "/btw")
	}
	if m.info == nil || !m.info.side {
		m.say(i18n.T("The side question is answered · /btw shows it"))
	}
}

func (m *model) handleSideKey(msg tea.KeyMsg) tea.Cmd {
	s, a := m.info, m.aside
	x := a.asked[a.at]
	page := max(1, m.height-11)
	step := func(by int, around bool) {
		n := len(a.asked)
		if at := a.at + by; around {
			a.at = (at + n) % n
		} else {
			a.at = min(max(0, at), n-1)
		}
		s.scroll = 0
	}
	switch msg.String() {
	case " ", "enter", "esc", "ctrl+c":
		m.info = nil
		if !x.done() {
			x.stop()
			a.asked = slices.DeleteFunc(a.asked, func(o *sideExchange) bool { return o == x })
		}
	case "up":
		s.scroll = max(0, s.scroll-1)
	case "down":
		s.scroll++
	case "pgup":
		s.scroll = max(0, s.scroll-page)
	case "pgdown":
		s.scroll += page
	case "home":
		s.scroll = 0
	case "end":
		s.scroll = 1 << 20 // the sheet stops at its end
	case "shift+left", "[":
		step(-1, false)
	case "shift+right", "]":
		step(1, false)
	case "tab":
		step(1, true)
	case "shift+tab":
		step(-1, true)
	case "x":
		a.asked = slices.DeleteFunc(a.asked, func(o *sideExchange) bool { return o != x && o.done() })
		a.at = slices.Index(a.asked, x)
	case "c":
		if x.answer != "" {
			via := copyToClipboard(x.answer)
			m.say(i18n.T("Copied the answer") + via)
		}
	case "f":
		if x.answer != "" {
			m.info = nil
			return m.forkSide(x)
		}
	}
	return nil
}

// forkSide starts a subagent that has this conversation, the question and its
// answer, and goes on from there with the tools.
func (m *model) forkSide(x *sideExchange) tea.Cmd {
	title := titleFromPrompt(x.question)
	if m.sessionID == "" {
		m.say(i18n.T("There is no conversation to give along yet"))
		return nil
	}
	c, id := m.opts.Client, m.sessionID
	out := subtaskMsg{command: "/subtask " + x.question, title: title, conv: id}
	task := "Go on from this side question about the conversation.\n\nQuestion: " + x.question + "\n\nThe answer so far: " + x.answer
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out.sub, out.err = c.Subtask(ctx, id, task, title)
		return out
	}
}

// sideTab draws the exchange that is looked at under the ones before it.
func (m *model) sideTab() []string {
	a, st := m.aside, m.styles
	var lines []string
	first := max(0, a.at-sideSeen)
	if first > 0 {
		lines = append(lines, st.dim.Render(i18n.F("%d earlier", first)))
	}
	for _, x := range a.asked[first:a.at] {
		lines = append(lines, clipMark+st.dim.Render("❯ "+strings.Join(strings.Fields(x.question), " ")))
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	x := a.asked[a.at]
	lines = append(lines, st.bold.Render("❯ "+strings.Join(strings.Fields(x.question), " ")), "")
	switch {
	case x.err != "":
		lines = append(lines, st.red.Render(x.err))
	case x.answer == "":
		lines = append(lines, st.dim.Render(i18n.T("Asked aside. The turn is not disturbed.")))
	default:
		lines = append(lines, strings.TrimRight(RenderAssistant(&m.opts, x.answer, flowWidth), "\n"))
	}
	return lines
}

func (m *model) sideHint(width int) string {
	a, hint, more := m.aside, i18n.Look(sideHint), i18n.Look(sideHints)
	switch {
	case strings.HasPrefix(m.notice(), i18n.T("Copied the answer")):
		return m.notice() // notices are above the prompt, which is not here
	case !a.asked[a.at].done():
		return i18n.Look(sideAsking)
	case len(a.asked) < 2:
		return hint
	case ansi.StringWidth(hint+more)+2 > width:
		return hint + "\n  " + strings.TrimPrefix(more, " · ")
	}
	return hint + more
}
