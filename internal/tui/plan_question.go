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
	on := m.opts.screen().ShowClearContextOnPlanAccept
	if on == nil || !*on || s.agent != "" || m.goal != nil || m.flow.active() {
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
	s := m.question
	id := s.approvalID
	return editFile("onlybash-plan-*.md", s.plan.text+"\n", func(path string, err error) tea.Msg {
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
	s := m.question
	switch {
	case msg.err != nil:
		m.history = append(m.history, m.errorLine(msg.err.Error()))
		return
	case s == nil || s.plan == nil || s.approvalID != msg.approvalID:
		m.history = append(m.history, m.errorLine("The plan is no longer asked about, so what you saved was not used."))
		return
	case msg.text == "" || msg.text == s.plan.text:
		return
	}
	s.plan.text, s.plan.edited, m.lastPlan = msg.text, true, msg.text
	s.questions[0].Question = planHead + msg.text + planTail
	s.picked[0], s.cursor[0], s.scroll = map[int]bool{}, 0, 0
	s.pauseEnds = time.Now().Add(questionPause)
}

// planHint names the key for the editor.
func (s *questionSheet) planHint() string {
	switch {
	case s.plan == nil:
		return ""
	case s.plan.edited:
		return "edited by you, ctrl+g to edit again · "
	}
	return "ctrl+g to edit the plan · "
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
	if clears {
		m.planMove = &planMove{text: p.text}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return questionAnsweredMsg{err: c.AnswerPlan(ctx, id, p.asked, answer, plan, clears)}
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
