package tui

import (
	"context"
	"math/rand/v2"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// planCommand runs /plan: turn on plan mode, or show the plan when it is
// on. Text after /plan is sent as a prompt in plan mode.
func (m *model) planCommand(args string) tea.Cmd {
	if m.opts.Permission == core.PermPlan {
		if args == "" {
			if strings.TrimSpace(m.lastPlan) == "" {
				m.sessionReply("/plan", "Already in plan mode. No plan written yet.", false)
			} else {
				m.sessionReply("/plan", "Current plan:\n"+m.lastPlan, false)
			}
			return nil
		}
	} else {
		m.sessionReply("/plan", "Turned on plan mode", false)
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
		m.sessionReply("/color", "Session color reset to default", false)
		return
	}
	code, ok := promptColors[name]
	if !ok {
		m.sessionReply("/color", "Unknown color "+name+". Choose one of: "+strings.Join(names, ", ")+", default.", true)
		return
	}
	m.opts.PromptColor = code
	m.sessionReply("/color", "Session color set to: "+name, false)
}

// promptRuleStyle colours the prompt bar's rules when /color set one.
func promptRuleStyle(o *Options, st *styles) style {
	if o.PromptColor == "" || o.Plain {
		return st.dim
	}
	return styleOf(lipgloss.NewStyle().Foreground(lipgloss.Color(o.PromptColor)))
}

// reloadSkillsCommand runs /reload-skills: fetch the skills again and say
// how many there are and what changed.
func (m *model) reloadSkillsCommand() tea.Cmd {
	c, dir, session, plugged := m.opts.Client, projectDir(&m.opts), m.sessionID, m.opts.PluginDirs
	if c == nil {
		m.sessionReply("/reload-skills", "No server to ask.", true)
		return nil
	}
	before := map[string]bool{}
	for _, s := range m.skillList {
		before[s.Name] = true
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := c.ListSkills(ctx, dir, session, plugged...)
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
	text := "Reloaded skills: " + plural(len(ownSkills(msg.list.Skills)), "skill", "skills") + " available"
	switch {
	case len(added) == 0 && len(removed) == 0:
		text += " (none added or removed)."
	default:
		var parts []string
		if len(added) > 0 {
			parts = append(parts, "added "+strings.Join(added, ", "))
		}
		if len(removed) > 0 {
			parts = append(parts, "removed "+strings.Join(removed, ", "))
		}
		text += " (" + strings.Join(parts, "; ") + ")."
	}
	m.sessionReply("/reload-skills", text, false)
}

// tasksCommand runs /tasks: this session's background work, the shells
// and subagents, running first.
func (m *model) tasksCommand() {
	var running, earlier []string
	for _, s := range m.shells {
		if !s.Background {
			continue
		}
		label := firstNonEmptyStr(s.Description, s.Command)
		kind := "shell "
		if s.MCP {
			kind = "MCP call "
		}
		line := kind + s.ID + " · " + oneLine(label)
		if s.State == "running" {
			if !s.StartedAt.IsZero() {
				line += " · running " + shortDuration(time.Since(s.StartedAt))
			}
			running = append(running, line)
		} else {
			earlier = append(earlier, line+" · "+s.State)
		}
	}
	for _, a := range m.subagents {
		if a.Script {
			continue
		}
		line := "agent " + firstNonEmptyStr(a.Name, a.AgentID) + " · " + oneLine(a.Brief)
		if a.State.Terminal() {
			earlier = append(earlier, line+" · "+strings.ToLower(string(a.State)))
		} else {
			running = append(running, line+" · "+strings.ToLower(string(a.State)))
		}
	}
	var b textBuilder
	if len(running) == 0 {
		b.WriteString("No tasks currently running")
	} else {
		b.WriteString("Running (" + strconv.Itoa(len(running)) + ")")
		for _, l := range running {
			b.WriteString("\n  " + l)
		}
	}
	b.WriteString("\nEarlier in this session (" + strconv.Itoa(len(earlier)) + ")")
	for _, l := range earlier {
		b.WriteString("\n  " + l)
	}
	m.sessionReply("/tasks", b.String(), false)
}

// doctorCommand runs /doctor: onlybash doctor's checks, shown under the
// command. /doctor fix has the agent repair what they find.
func (m *model) doctorCommand(args string) tea.Cmd {
	remote := m.opts.RemoteServer
	if strings.TrimSpace(args) != "" {
		if remote {
			m.sessionReply("/doctor", "The agent works on another computer and cannot repair this one.", true)
			return nil
		}
		return m.runSkill("/doctor", args)
	}
	m.sessionReply("/doctor", "checking…", false)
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
			text += "\n\n/doctor fix has the agent repair what it can. It asks before each change."
		}
		return sideAnswerMsg{at: at, command: "/doctor", text: text}
	}
}
