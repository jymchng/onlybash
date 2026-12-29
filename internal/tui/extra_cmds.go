package tui

import (
	"context"
	"math/rand/v2"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// planCommand runs /plan: turn on plan mode, or show the plan when it is
// on. Text after /plan is sent as a prompt in plan mode.
func (m *model) planCommand(args string) tea.Cmd {
	if args == "open" {
		return m.openLastPlan()
	}
	if m.plansBeside() {
		return m.planBesideCommand(args)
	}
	if m.opts.Permission == core.PermPlan {
		if args == "" {
			if strings.TrimSpace(m.lastPlan) == "" {
				m.sessionReply("/plan", i18n.T("Already in plan mode. No plan written yet."), false)
			} else {
				m.sessionReply("/plan", i18n.T("Current plan:")+"\n"+m.lastPlan, false)
			}
			return nil
		}
	} else {
		m.sessionReply("/plan", i18n.T("Turned on plan mode"), false)
	}
	push := m.choosePermission(core.PermPlan)
	if args == "" || m.running {
		return push
	}
	m.history = append(m.history, RenderUserTurn(&m.opts, wrapPrompt(args, flowWidth)))
	m.startTurn()
	return tea.Batch(push, m.submitTyped(args))
}

// promptColors are /color's choices: the prompt bar's ANSI colour.
var promptColors = map[string]string{
	"red": "9", "blue": "12", "green": "10", "yellow": "11",
	"purple": "13", "orange": "208", "pink": "205", "cyan": "14",
}

// colorCommand runs /color [name|default]: the prompt bar's colour for
// this session. No name picks one at random.
func (m *model) colorCommand(args string) {
	name := strings.ToLower(strings.TrimSpace(args))
	names := make([]string, 0, len(promptColors))
	for n := range promptColors {
		names = append(names, n)
	}
	sort.Strings(names)
	switch {
	case name == "":
		name = names[rand.IntN(len(names))]
	case name == "default" || name == "reset":
		m.opts.PromptColor = ""
		m.sessionReply("/color", i18n.T("Session color reset to default"), false)
		return
	}
	code, ok := promptColors[name]
	if !ok {
		m.sessionReply("/color", i18n.F("Unknown color %s. Choose one of: %s, default.", name, strings.Join(names, ", ")), true)
		return
	}
	m.opts.PromptColor = code
	m.sessionReply("/color", i18n.T("Session color set to: ")+name, false)
}

// promptRuleStyle colours the prompt bar's rules when /color set one.
func promptRuleStyle(o *Options, st *styles) style {
	if o.PromptColor == "" && st.accents != nil {
		return st.rule
	}
	if o.PromptColor == "" || o.Plain {
		return st.dim
	}
	return styleOf(lipgloss.NewStyle().Foreground(lipgloss.Color(o.PromptColor)))
}

// reloadSkillsCommand runs /reload-skills: fetch the skills again and say
// how many there are and what changed.
func (m *model) reloadSkillsCommand() tea.Cmd {
	c, dir, session, more := m.opts.Client, projectDir(&m.opts), m.sessionID, m.opts.folders()
	if c == nil {
		m.sessionReply("/reload-skills", i18n.T("No server to ask."), true)
		return nil
	}
	before := map[string]bool{}
	for _, s := range m.skillList {
		before[s.Name] = true
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := c.ListSkills(ctx, dir, session, more)
		return skillsReloadedMsg{list: list, err: err, before: before}
	}
}

// skillsReloadedMsg carries /reload-skills' fetch and the names before it.
type skillsReloadedMsg struct {
	list   *client.SkillList
	err    error
	before map[string]bool
}

// applySkillsReloaded records /reload-skills' fetch and reports it.
func (m *model) applySkillsReloaded(msg skillsReloadedMsg) {
	if msg.err != nil {
		m.sessionReply("/reload-skills", m.errText(msg.err, "/reload-skills"), true)
		return
	}
	m.applySkills(skillsLoadedMsg{list: msg.list})
	var added, removed []string
	now := map[string]bool{}
	for _, s := range msg.list.Skills {
		now[s.Name] = true
		if !msg.before[s.Name] {
			added = append(added, s.Name)
		}
	}
	for n := range msg.before {
		if !now[n] {
			removed = append(removed, n)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	text := i18n.N(len(ownSkills(msg.list.Skills)), "Reloaded skills: %d skill available", "Reloaded skills: %d skills available")
	switch {
	case len(added) == 0 && len(removed) == 0:
		text += i18n.T(" (none added or removed).")
	default:
		var parts []string
		if len(added) > 0 {
			parts = append(parts, i18n.T("added ")+strings.Join(added, ", "))
		}
		if len(removed) > 0 {
			parts = append(parts, i18n.T("removed ")+strings.Join(removed, ", "))
		}
		text += " (" + strings.Join(parts, "; ") + ")."
	}
	m.sessionReply("/reload-skills", text, false)
}

// tasksCommand runs /tasks: this session's background work, the shells, MCP
// calls, workflows, subagents, reminders, goal and copies, as the Background
// dialog's list.
func (m *model) tasksCommand() tea.Cmd {
	m.bgFocus, m.bg = false, &bgSheet{}
	m.menuOpen, m.mentionOpen = false, false
	return tea.Batch(m.pollShells(), m.scheduleShellPoll(), m.loadOthers())
}

// doctorCommand runs /doctor: onlybash doctor's checks, shown under the
// command. /doctor fix has the agent repair what they find.
func (m *model) doctorCommand(args string) tea.Cmd {
	remote := m.opts.RemoteServer
	if strings.TrimSpace(args) != "" {
		if remote {
			m.sessionReply("/doctor", i18n.T("The agent works on another computer and cannot repair this one."), true)
			return nil
		}
		return m.runSkill("/doctor", args)
	}
	m.sessionReply("/doctor", i18n.T("checking…"), false)
	at := len(m.history) - 2
	return func() tea.Msg {
		exe, err := os.Executable()
		if err != nil {
			return sideAnswerMsg{at: at, command: "/doctor", err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, exe, "doctor").CombinedOutput()
		text := strings.TrimRight(stripANSI(string(out)), "\n")
		if text == "" && err != nil {
			return sideAnswerMsg{at: at, command: "/doctor", err: err}
		}
		if err != nil && !remote {
			text += "\n\n" + i18n.T("/doctor fix has the agent repair what it can. It asks before each change.")
		}
		return sideAnswerMsg{at: at, command: "/doctor", text: text}
	}
}
