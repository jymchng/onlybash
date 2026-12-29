package tui

// /schedule (PRD-063): lists the scheduled prompts; /schedule add shows what
// would be saved and saves it only after "y".

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/schedule"
)

// scheduleMsg answers /schedule: list, or the schedule to confirm, or the
// saved one.
type scheduleMsg struct {
	command string
	list    []*core.ScheduleView
	ask     *core.ScheduleRequest // set with view: confirm it
	view    *core.ScheduleView
	saving  bool // the answer to a "y"
	err     error
}

func (m *model) scheduleCommand(args string) tea.Cmd {
	c, command := m.opts.Client, strings.TrimSpace("/schedule "+args)
	if c == nil {
		m.sessionReply(command, i18n.T("Schedules need the daemon"), true)
		return nil
	}
	words, err := schedule.Split(args)
	if err != nil {
		m.sessionReply(command, err.Error(), true)
		return nil
	}
	if len(words) == 0 || (len(words) == 1 && words[0] == "list") {
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			list, err := c.ListSchedules(ctx)
			return scheduleMsg{command: command, list: list, err: err}
		}
	}
	if words[0] != "add" {
		m.sessionReply(command, "Usage: /schedule, or /"+schedule.AddUsage+"\nThe rest is on the command line: onlybash schedule show|pause|resume|run|rm ID", true)
		return nil
	}
	in, err := schedule.ParseAdd(words[1:], m.opts.Workspace)
	if err != nil {
		m.sessionReply(command, err.Error()+"\nUsage: /"+schedule.AddUsage, true)
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		v, err := c.CreateSchedule(ctx, in, true)
		return scheduleMsg{command: command, ask: &in, view: v, err: err}
	}
}

func (m *model) applySchedule(msg scheduleMsg) {
	switch {
	case msg.err != nil:
		text, again := "", msg.command
		if msg.saving {
			text, again = i18n.T("Not saved. "), "/schedule add …"
		}
		m.sessionReply(msg.command, text+m.errText(msg.err, again), true)
	case msg.ask != nil:
		m.confirmSchedule = msg.ask
		m.sessionReply(msg.command, schedule.Card(msg.view)+schedule.Reboot+"\nSave this schedule? (y/n)", false)
	case msg.view != nil:
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.F("Saved %s · first run %s", msg.view.ID, schedule.Next(msg.view.Schedule)))+"\n\n")
	case len(msg.list) == 0:
		m.sessionReply(msg.command, i18n.T("No schedules. Add one with /schedule add --daily 09:00 PROMPT"), false)
	default:
		lines := make([]string, 0, len(msg.list))
		for _, v := range msg.list {
			lines = append(lines, fmt.Sprintf("%s  %s · %s · next %s · %s", v.ID, schedule.Clean(v.Name), v.When(), schedule.Next(v.Schedule), schedule.Status(v.Schedule)))
		}
		m.sessionReply(msg.command, strings.Join(lines, "\n"), false)
	}
}

// answerSchedule answers "Save this schedule? (y/n)".
func (m *model) answerSchedule(text string) tea.Cmd {
	in, c := *m.confirmSchedule, m.opts.Client
	m.confirmSchedule = nil
	m.addPrompt(text)
	if !saidYes(text) {
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("Not saved"))+"\n\n")
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		v, err := c.CreateSchedule(ctx, in, false)
		return scheduleMsg{command: "/schedule add", view: v, saving: true, err: err}
	}
}
