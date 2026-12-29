package tui

// "/plan open": the last plan in its panel (plan_panel.go), and how it goes on
// from there. The question is the one about a new plan, but nobody waits for
// its answer: it chooses the permission mode and sends a prompt.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

// openLastPlan is /plan open. To look at the plan changes nothing.
func (m *model) openLastPlan() tea.Cmd {
	plan := strings.TrimSpace(m.lastPlan)
	if plan == "" {
		m.sessionReply("/plan open", i18n.T("No plan written yet."), false)
		return nil
	}
	if v := m.side.plan; v == nil || v.text != plan {
		m.side.plan = newPlanView(m, plan)
	}
	m.focusPlan()
	return m.fitWindow(m.side.window, m.height)
}

// goOn are the ways a plan from before can be carried out: what each answer
// says, and the mode it leads to. The first is never looser than the mode that
// is on, except out of plan mode, where every answer is a choice of the mode.
func (m *model) goOnModes() (options []core.QuestionOption, modes map[string]core.PermissionMode) {
	const accept, manual = "Yes, and auto-accept edits", "Yes, and manually approve edits"
	modes = map[string]core.PermissionMode{accept: core.PermAcceptEdits, manual: core.PermManual}
	edits := core.QuestionOption{Label: accept, Description: "File edits run without asking"}
	asks := core.QuestionOption{Label: manual, Description: "Each edit asks first"}
	switch now := m.opts.Permission; now {
	case core.PermPlan:
		return []core.QuestionOption{edits, asks}, modes
	case core.PermManual, "":
		return []core.QuestionOption{asks, edits}, modes
	case core.PermAcceptEdits:
		return []core.QuestionOption{edits, asks}, modes
	default:
		label, _ := permLabel(now)
		stay := "Yes, with " + strings.TrimLeft(label, "⏵⏸ ")
		modes[stay] = now
		return []core.QuestionOption{{Label: stay, Description: "The permission mode stays as it is"}, asks}, modes
	}
}

// askAboutPlan asks how the plan in the panel goes on. It reports whether the
// key was for that.
func (m *model) askAboutPlan() bool {
	v := m.side.plan
	switch {
	case m.viewKey != "" || m.question != nil:
		return false
	case m.running || m.compacting || m.shellRunning:
		m.say(i18n.T("The plan can go on once this turn has ended"))
		return true
	}
	options, modes := m.goOnModes()
	no := core.QuestionOption{Label: "No, keep planning", Description: "Nothing is sent"}
	if len(v.notes) > 0 || v.edited {
		no.Description = "Send what you changed and commented on, and get a new plan"
	}
	q := core.Question{Kind: core.QuestionPlan, Header: "Plan", Question: planHead + v.text + planTail, Options: append(options, no)}
	s := &questionSheet{questions: []core.Question{q}, cursor: []int{0}, picked: []map[int]bool{{}}, other: []string{""}}
	s.plan = &planSheet{asked: q.Question, text: v.text, edited: v.edited, modes: modes}
	m.question = s
	m.leavePlan()
	return true
}

// goOnWithPlan does what the answer to askAboutPlan says.
func (m *model) goOnWithPlan(s *questionSheet) tea.Cmd {
	v, answer := m.side.plan, s.answer(0)
	if v == nil {
		return nil
	}
	notes := core.PlanCommentsText(v.notes)
	mode, yes := s.plan.modes[answer]
	var parts []string
	var cmd tea.Cmd
	switch {
	case yes:
		if mode != m.opts.Permission {
			cmd = m.choosePermission(mode)
		}
		parts = append(parts, runtime.PlanPrompt+v.text)
	case answer != "No, keep planning":
		parts = append(parts, "About the plan: "+answer)
	}
	if !yes && v.edited {
		parts = append(parts, "I changed the plan. This version replaces yours:\n\n"+v.text)
	}
	if notes != "" {
		parts = append(parts, runtime.PlanCommentsHead+"\n"+notes)
	}
	if len(parts) == 0 {
		return cmd
	}
	if !yes {
		parts = append(parts, "Revise the plan and show it again. Do not carry it out yet.")
	}
	v.notes, v.edited, v.open, v.focus, m.side.askPlan = nil, false, false, false, false
	text := strings.Join(parts, "\n\n")
	if m.running { // something else began meanwhile
		m.enqueue(text)
		return cmd
	}
	m.addPrompt(text)
	m.startTurn()
	return tea.Batch(cmd, m.submit(text))
}

// planOf is the last plan in what was loaded of a conversation, as the person
// left it.
func planOf(entries []map[string]any) string {
	changed := map[string]string{}
	for i := len(entries) - 1; i >= 0; i-- {
		en := entries[i]
		if en["role"] == "tool" && str(en["name"]) == "exit_plan_mode" {
			changed[str(en["tool_call_id"])] = runtime.ChangedPlanIn(str(en["content"]))
			continue
		}
		calls, _ := en["tool_calls"].([]any)
		for k := len(calls) - 1; k >= 0; k-- {
			call, _ := calls[k].(map[string]any)
			if str(call["name"]) != "exit_plan_mode" {
				continue
			}
			plan := changed[str(call["id"])]
			if plan == "" {
				plan, _ = decodeArgsMap(call["arguments"])["plan"].(string)
			}
			if plan = strings.TrimSpace(plan); plan != "" {
				return plan
			}
		}
	}
	return ""
}
