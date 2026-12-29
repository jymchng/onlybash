package tui

// "/plan" where a plan has room beside the conversation, after Claude Code's
// plan sidebar: the permission mode stays as it is while the agent plans.

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

// plansBeside reports that /plan leaves the permission mode alone: there is
// room for the plan, and plan mode is not on.
func (m *model) plansBeside() bool {
	return m.side != nil && m.side.window >= sideFits && m.opts.ScreenReader == "" && m.opts.Permission != core.PermPlan
}

// planBesideCommand is /plan there: args, or else the next prompt, gets a plan.
func (m *model) planBesideCommand(args string) tea.Cmd {
	m.side.askPlan = true
	if args == "" || m.running {
		m.sessionReply("/plan", i18n.T("Your next prompt gets a plan first. The permission mode stays as it is; shift+tab turns on plan mode."), false)
		return nil
	}
	m.history = append(m.history, RenderUserTurn(&m.opts, wrapPrompt(args, flowWidth)))
	m.startTurn()
	return m.submitTyped(args)
}

// planMetadata tells the runtime where a plan is shown, and that this prompt
// asks for one.
func (m *model) planMetadata(md map[string]string) {
	if m.side == nil {
		return
	}
	asked := m.side.askPlan
	m.side.askPlan = false
	if !m.plansBeside() {
		return
	}
	md[runtime.PlanBesideKey] = "true"
	if asked {
		md[runtime.PlanAskedKey] = "true"
	}
}
