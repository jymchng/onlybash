package tui

// "/plan open": the last plan beside the conversation, or in the editor where
// there is no room for it.

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

type lastPlanMsg struct {
	was, text string
	err       error
}

// openLastPlan is /plan open. As in Claude Code the editor also turns on plan
// mode; to look at the plan beside the conversation changes nothing.
func (m *model) openLastPlan() tea.Cmd {
	plan := strings.TrimSpace(m.lastPlan)
	switch {
	case plan == "":
		m.sessionReply("/plan open", "No plan written yet.", false)
		return nil
	case m.showsFiles():
		v := &fileView{name: "Plan", focus: true}
		v.f.path = "plan.md"
		for _, l := range strings.Split(plan, "\n") {
			v.f.lines = append(v.f.lines, " "+l)
		}
		v.f.scan()
		m.side.file = v
		m.panelFocus, m.bgFocus = false, false
		return m.fitWindow(m.side.window, m.height)
	}
	var push tea.Cmd
	if m.opts.Permission != core.PermPlan {
		push = m.choosePermission(core.PermPlan)
	}
	return tea.Batch(push, editFile("onlybash-plan-*.md", plan+"\n", func(path string, err error) tea.Msg {
		msg := lastPlanMsg{was: plan, err: err}
		if err == nil {
			var data []byte
			data, msg.err = os.ReadFile(path)
			msg.text = strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		}
		return msg
	}))
}

// lastPlanEdited puts a changed plan into the prompt: only what is sent reaches
// the model.
func (m *model) lastPlanEdited(msg lastPlanMsg) {
	switch {
	case msg.err != nil:
		m.history = append(m.history, m.errorLine(msg.err.Error()))
	case msg.text == "" || msg.text == msg.was:
	case m.composedInput() != "":
		m.lastPlan = msg.text
		m.sessionReply("/plan open", "The plan is changed for /plan only: the prompt was not empty. Send what you changed.", false)
	default:
		m.lastPlan = msg.text
		m.setComposed("Use this plan instead:\n\n" + msg.text)
		m.say("Your plan is in the prompt: Enter sends it")
	}
}
