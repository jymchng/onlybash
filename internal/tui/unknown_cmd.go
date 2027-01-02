package tui

// A "/name" that is no command is not sent to the model: it would be paid
// for, and the model might act on it. Claude Code answers "Unknown command:
// /hepl. Did you mean /help?" in the terminal.

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/editdist"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/skills"
)

// launchCommand runs the command given as the prompt argument.
type launchCommand struct{}

// commandLookedUpMsg carries the skills as they are now, for a typed name
// that was not among those known.
type commandLookedUpMsg struct {
	text string
	list *client.SkillList
	err  error
	main bool // it waited in the queue of the terminal's own conversation
}

// unknownCommand reports whether text is written as a command and names none
// known so far.
func (m *model) unknownCommand(text string) bool {
	if m.opts.DisableSlashCommands {
		return false
	}
	if _, _, ok := m.slashLine(text); ok {
		return false
	}
	name, ok := skills.CommandName(text)
	// The servers of --mcp-config are known to the daemon alone: it says so if
	// they have no such prompt.
	return ok && (m.opts.MCPConfig == "" || !strings.HasPrefix(name, "mcp__") && !strings.Contains(name, ":"))
}

// isCommand reports whether text is a command, known or not.
func (m *model) isCommand(text string) bool {
	_, _, ok := m.slashLine(text)
	return ok || m.unknownCommand(text)
}

// runCommandLine runs a line for which isCommand holds.
func (m *model) runCommandLine(text string) tea.Cmd {
	if name, args, ok := m.slashLine(text); ok {
		return m.execCommandArgs(name, args)
	}
	return m.lookUpCommand(text)
}

// lookUpCommand fetches the skills again before a name is called unknown:
// they may not have arrived yet, or the skill is new on the disk.
func (m *model) lookUpCommand(text string) tea.Cmd {
	c, dir, session, more := m.opts.Client, projectDir(&m.opts), m.sessionID, m.opts.folders()
	if c == nil {
		m.reportUnknownCommand(text)
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := c.ListSkills(ctx, dir, session, more)
		return commandLookedUpMsg{text: text, list: list, err: err}
	}
}

func (m *model) applyLookedUp(msg commandLookedUpMsg) tea.Cmd {
	if msg.err != nil {
		name, _ := skills.CutCommand(msg.text)
		m.commandProblem(msg.text, i18n.F("%s did not run: the skills could not be read. ", name)+m.errText(msg.err, ""))
		return nil
	}
	m.applySkills(skillsLoadedMsg{list: msg.list, agents: m.agentDefs})
	name, args, ok := m.slashLine(msg.text)
	switch {
	case !ok:
		m.reportUnknownCommand(msg.text)
		return nil
	case m.running || m.compacting || m.shellRunning || m.moving:
		m.queued = append(m.queued, msg.text)
		m.queuePlaceholder()
		return nil
	}
	if msg.main {
		return m.inMain(func() tea.Cmd { return m.execCommandArgs(name, args) })
	}
	return m.execCommandArgs(name, args)
}

func (m *model) reportUnknownCommand(text string) {
	name, _ := skills.CutCommand(text)
	said := i18n.F("Unknown command: %s", name)
	if near := m.nearestCommand(name); near != "" {
		said = i18n.F("Unknown command: %s. Did you mean %s?", name, near)
	}
	m.commandProblem(text, said)
}

// commandProblem says why a typed command did not run, in the view it was
// typed in.
func (m *model) commandProblem(text, said string) {
	if m.viewKey != "" {
		m.goalViewNote(m.styles.red.Render(wrapPrompt(said, flowWidth)) + "\n\n")
		return
	}
	m.sessionReply(text, said, true)
}

// nearestCommand is the command or alias closest to a mistyped name, or "".
func (m *model) nearestCommand(name string) string {
	var known []string
	for _, c := range slashCommandsWith("", m.skillCmds...) {
		known = append(known, strings.TrimPrefix(c.Name, "/"))
		for _, a := range c.Aliases {
			known = append(known, strings.TrimPrefix(a, "/"))
		}
	}
	if near := editdist.Closest(strings.ToLower(strings.TrimPrefix(name, "/")), known); near != "" {
		return "/" + near
	}
	return ""
}
