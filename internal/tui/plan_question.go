package tui

// The question about a plan (exit_plan_mode), after Claude Code's: Ctrl+G opens
// the plan in the editor, what was saved is shown in its place and is what an
// approval approves; and with showClearContextOnPlanAccept a first answer
// carries the plan out in a new conversation that knows nothing but the plan.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

const (
	planHead = "Here is OnlyBash's plan:\n\n"
	planTail = "\n\nWould you like to proceed?"
)

// planSheet is what a question about a plan has besides.
type planSheet struct {
	asked  string // the question as it came, which its answer names
	text   string // the plan as it is shown
	edited bool
	clear  string // the label of the answer that clears the context, "" without
	first  string // the label of the answer it stands for
	// modes are what the answers lead to when nobody waits for one
	// (plan_open.go), nil for the agent's question.
	modes map[string]core.PermissionMode
}

// planEditedMsg brings the plan back from the editor.
type planEditedMsg struct {
	approvalID string
	text       string
	err        error
}

// planMove is an approved plan that waits for its turn to end, to go on in a
// new conversation.
type planMove struct{ text string }

// openPlan makes s the question about a plan, when it is one.
func (m *model) openPlan(s *questionSheet) {
	q := &s.questions[0]
	if !s.single() || q.Kind != core.QuestionPlan || len(q.Options) == 0 {
		return
	}
	p := &planSheet{asked: q.Question, first: q.Options[0].Label}
	p.text = strings.TrimSuffix(strings.TrimPrefix(q.Question, planHead), planTail)
	s.plan, m.lastPlan = p, p.text
	m.side.plan = newPlanView(m, p.text)
	m.side.plan.question, m.side.plan.open = s.approvalID, true
	on := m.opts.screen().ShowClearContextOnPlanAccept
	if on == nil || !*on || s.agent != "" || m.goal != nil || m.keptGoal() != nil || m.flow.active() {
		return // a goal belongs to the conversation that has it
	}
	used := ""
	if m.ctxPercent > 0 {
		used = fmt.Sprintf(" (%d%% used)", m.ctxPercent)
	}
	p.clear = "Yes, clear context" + used + " and " + strings.TrimPrefix(p.first, "Yes, and ")
	q.Options = append([]core.QuestionOption{{Label: p.clear, Description: "Start a new conversation with nothing but the plan"}}, q.Options...)
}

// editPlan opens the plan in the editor.
func (m *model) editPlan() tea.Cmd {
	id, text := "", ""
	if s := m.question; s != nil && s.plan != nil {
		id, text = s.approvalID, s.plan.text
	} else {
		text = m.side.plan.text
	}
	return editFile("onlybash-plan-*.md", text+"\n", func(path string, err error) tea.Msg {
		if err != nil {
			return planEditedMsg{approvalID: id, err: err}
		}
		data, err := os.ReadFile(path)
		return planEditedMsg{approvalID: id, text: strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), err: err}
	})
}

// applyPlanEdit shows the plan as it was saved. Nothing is approved by it, and
// the keys typed until it is on the screen are no answer.
func (m *model) applyPlanEdit(msg planEditedMsg) {
	s, v := m.question, m.side.plan
	if s != nil && s.plan == nil {
		s = nil // of something else
	}
	switch {
	case msg.err != nil:
		m.history = append(m.history, m.errorLine(msg.err.Error()))
		return
	case msg.approvalID != "" && (s == nil || s.approvalID != msg.approvalID), msg.approvalID == "" && (v == nil || v.question != ""):
		m.history = append(m.history, m.errorLine(i18n.T("The plan is no longer asked about, so what you saved was not used.")))
		return
	case msg.text == "" || s != nil && msg.text == s.plan.text || s == nil && msg.text == v.text:
		return
	}
	m.lastPlan = msg.text
	if v != nil {
		v.setText(msg.text)
		v.edited = true
	}
	if s == nil {
		return
	}
	s.plan.text, s.plan.edited = msg.text, true
	s.questions[0].Question = planHead + msg.text + planTail
	s.picked[0], s.cursor[0], s.scroll = map[int]bool{}, 0, 0
	if v != nil {
		s.standOnNo(v)
	}
	s.pauseEnds = time.Now().Add(questionPause)
}

// planAsked is the text of a question, without the plan where that is beside
// it, and with what goes along with the answer.
func (m *model) planAsked(s *questionSheet, text string, say tongue) string {
	v := m.askedPlan()
	if v == nil {
		return text
	}
	if m.planBeside() {
		text = say.say(i18n.Mark("OnlyBash's plan is beside the conversation.")) + planTail
	}
	if n := len(v.notes); n > 0 {
		text = strings.TrimSuffix(text, planTail) + "\n\n" + say.sayf(pluralWord(n, i18n.Mark("%d comment on the plan goes with your answer."), i18n.Mark("%d comments on the plan go with your answer.")), n) + planTail
	}
	return text
}

// planHint names the key for the editor.
func (s *questionSheet) planHint(say tongue) string {
	switch {
	case s.plan == nil:
		return ""
	case s.plan.edited:
		return say.say(i18n.Mark("→ to comment · edited by you, ctrl+g to edit again · "))
	}
	return say.say(i18n.Mark("→ to comment · ctrl+g to edit the plan · "))
}

// submitPlan sends the answer to a question about a plan.
func (m *model) submitPlan(s *questionSheet) tea.Cmd {
	p, c, id, answer := s.plan, m.opts.Client, s.approvalID, s.answer(0)
	clears, plan := p.clear != "" && answer == p.clear, ""
	if clears {
		answer = p.first
	}
	if p.edited {
		plan = p.text
	}
	if c == nil {
		return nil
	}
	var notes []core.PlanComment
	if v := m.side.plan; v != nil && v.question == id {
		notes = v.notes
		v.notes, v.edited = nil, false // they are sent
	}
	said := core.PlanCommentsText(notes)
	if said != "" {
		var b textBuilder
		for _, l := range strings.Split(said, "\n") {
			b.WriteString("     " + m.styles.dim.Render(shownText(l)) + "\n")
		}
		m.history = append(m.history, b.String()+"\n")
	}
	if clears {
		if m.planMove = (&planMove{text: p.text}); said != "" {
			m.planMove.text += "\n\n" + runtime.PlanCommentsHead + "\n" + said
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return questionAnsweredMsg{err: c.AnswerPlan(ctx, id, p.asked, answer, plan, notes, clears)}
	}
}

// movePlan starts the conversation that carries out an approved plan, once the
// turn that made the plan has ended.
func (m *model) movePlan() tea.Cmd {
	p := m.planMove
	if p == nil || m.running || m.compacting || m.shellRunning || m.viewKey != "" {
		return nil
	}
	m.planMove = nil
	if m.notify.turnEnd != turnEndedWell {
		return nil // it was stopped, or failed: the person says what is next
	}
	left := m.clearCommand("")
	text := runtime.PlanPrompt + p.text
	m.addPrompt(text)
	m.startTurn()
	return tea.Batch(left, m.submit(text))
}
