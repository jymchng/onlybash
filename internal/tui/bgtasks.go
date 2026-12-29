package tui

// What /tasks lists besides shells and subagents: the reminders of the
// conversation on screen with its /loop, its goal, and the copies made of it
// with /fork. x asks before it stops one.

import (
	"context"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/schedule"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Kinds of bgOther.
const (
	bgReminder = "reminder"
	bgLoop     = "loop"
	bgGoal     = "goal"
	bgCopy     = "copy"
)

// bgOther is such a row.
type bgOther struct {
	kind, id    string // of the schedule or the session
	name, about string
	ended       bool
	open        *subagentEntry // a copy's conversation
}

// bgMsg changes the open dialog, or says how a stop went.
type bgMsg func(*model) tea.Cmd

// bgOthersEvery is how often the open list reads reminders and copies again.
const bgOthersEvery = 3 * time.Second

// maxCopies bounds how many copies are listed, the newest.
const maxCopies = 20

// loadOthers reads the reminders and copies while the dialog is open.
func (m *model) loadOthers() tea.Cmd {
	c, session, sheet := m.opts.Client, m.shownSession(), m.bg
	if c == nil || session == "" || sheet == nil {
		return nil
	}
	return tea.Batch(m.loadReminders(), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		copies, err := fetchCopies(ctx, c, session)
		return bgMsg(func(m *model) tea.Cmd {
			if m.bg != sheet || m.shownSession() != session {
				return nil
			}
			if err == nil { // else the poll of the shells says it
				sheet.copies = copies
			}
			return tea.Tick(bgOthersEvery, func(time.Time) tea.Msg {
				return bgMsg(func(m *model) tea.Cmd {
					if m.bg != sheet {
						return nil
					}
					return m.loadOthers()
				})
			})
		})
	})
}

func fetchCopies(ctx context.Context, c *client.Client, session string) ([]bgOther, error) {
	list, err := c.ListSessions(ctx, hubSessionFilter(""))
	if err != nil {
		return nil, err
	}
	var out []bgOther
	for i := len(list) - 1; i >= 0 && len(out) < maxCopies; i-- {
		s := list[i]
		if s.CopyOf != session || s.Branched {
			continue
		}
		f := hubTaskFilter("")
		f["session_id"] = s.ID
		tasks, err := c.ListTasks(ctx, f)
		if err != nil {
			return nil, err
		}
		o := bgOther{kind: bgCopy, id: s.ID, name: firstNonEmptyStr(s.Title, s.ID), about: i18n.T("waits for its first prompt"),
			open: &subagentEntry{HubSession: true, SessionID: s.ID, AgentID: s.AgentID, Directory: s.Workspace, Model: s.Model, Provider: s.Provider, Started: s.CreatedAt}}
		o.open.Name = o.name
		if len(tasks) > 0 {
			t := tasks[len(tasks)-1]
			o.open.TaskID, o.open.State, o.open.Brief, o.open.Error = t.ID, t.State, previewOneLine(typedPrompt(t.Input)), t.Error
			o.about, o.ended = stateWord(string(t.State)), t.State.Terminal()
			switch {
			case t.State == core.TaskWaitingApproval:
				o.about = i18n.T("needs input")
			case !o.ended:
				o.about = i18n.T("running")
			}
		} else if !s.Background {
			o.about, o.ended = i18n.T("stopped"), true
		}
		out = append(out, o)
	}
	return out, nil
}

// otherRows are the reminders, the goal and the copies.
func (m *model) otherRows() (out []bgOther) {
	if r := m.reminders; r != nil && r.session == m.shownSession() {
		for _, s := range r.list {
			next := schedule.Next(s.Schedule)
			if s.NextAt != nil && time.Until(*s.NextAt) < 24*time.Hour {
				next = m.opts.clock(*s.NextAt)
			}
			o := bgOther{kind: bgReminder, id: s.ID, name: s.Prompt, about: i18n.F("next %s", next)}
			if s.Reminder == core.ReminderWake {
				o.kind = bgLoop
			} else if s.At == nil {
				o.about = s.When() + " · " + o.about
			}
			if s.Status != core.ScheduleActive {
				o.about += " · " + stateWord(string(s.Status))
			}
			out = append(out, o)
		}
	}
	if g, remote := m.shownGoal(); g != nil {
		out = append(out, bgOther{kind: bgGoal, name: g.cond, about: i18n.Look(g.status()) + " · " + shortDuration(time.Since(g.set))})
	} else if remote != nil {
		out = append(out, bgOther{kind: bgGoal, name: remote.Condition, about: stateWord(remote.Status) + i18n.T(" · another terminal")})
	}
	if m.bg != nil {
		out = append(out, m.bg.copies...)
	}
	return out
}

// openOther shows a goal's sheet, a copy's conversation or a reminder's page.
func (m *model) openOther(o *bgOther) tea.Cmd {
	switch o.kind {
	case bgGoal:
		m.bg = nil
		return m.goalCommand("")
	case bgCopy:
		m.bg = nil
		return m.viewAgent(*o.open)
	}
	m.bg.other, m.bg.ask = o, false
	return nil
}

func (m *model) otherKey(key string) tea.Cmd {
	b := m.bg
	o := b.other
	switch {
	case key == "ctrl+c", key == "esc" && !b.ask:
		m.bg = nil
	case !b.ask && key == "x":
		b.ask, b.yes = true, false
	case !b.ask && key != "left" && key != "enter" && key != " ":
	case b.ask && (key == "up" || key == "down"):
		b.yes = !b.yes
	case b.ask && (key == "y" || key == "enter" && b.yes):
		b.other = nil
		return m.stopOther(o)
	case !b.ask || key == "n" || key == "esc" || key == "enter":
		b.other = nil
	}
	return nil
}

// stopOther does what the question asked.
func (m *model) stopOther(o *bgOther) tea.Cmd {
	c := m.opts.Client
	if o.kind == bgGoal {
		g, remote := m.shownGoal()
		if g != nil && g.cond == o.name || g == nil && remote != nil && remote.Condition == o.name {
			return m.goalCommand("clear")
		}
		return nil // met, or another one by now
	}
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		var err error
		said := i18n.F("Removed the %s: ", stateWord(o.kind))
		if o.kind == bgCopy {
			said = i18n.F("Stopped the copy (onlybash attach %s opens it): ", o.id)
			var s *core.Session
			if s, err = c.GetSession(ctx, o.id); err == nil {
				err = StopSession(ctx, c, s, io.Discard)
			}
		} else if err = c.DeleteSchedule(ctx, o.id); client.IsNotFound(err) {
			err = nil // it ran for the last time
		}
		return bgMsg(func(m *model) tea.Cmd {
			if err != nil {
				m.history = append(m.history, m.errorLine(i18n.F("Could not stop the %s. ", stateWord(o.kind))+m.errText(err, "")))
			} else {
				m.history = append(m.history, m.styles.dim.Render("  "+said+truncate(termtext.Printable(oneLine(o.name)), 60))+"\n\n")
			}
			return m.loadOthers()
		})
	}
}

// renderOther draws a reminder's page, or the question before a stop.
func (m *model) renderOther(out *textBuilder, width int) {
	b, st := m.bg, m.styles
	o := b.other
	line, pointer := cutLines(out, "  ", max(10, width-4)), pointedRows(st)
	title, then := i18n.F("Remove this %s?", stateWord(o.kind)), i18n.T("It does not come up again. A turn that runs goes on.")
	switch {
	case !b.ask:
		title = capitalize(stateWord(o.kind))
	case o.kind == bgGoal:
		title, then = i18n.T("Clear this goal?"), i18n.T("No further turn starts for it. A turn that runs goes on.")
	case o.kind == bgCopy:
		title, then = i18n.T("Stop this copy?"), i18n.T("Its turn ends. The conversation is kept.")
	}
	line(st.bold.Render(title))
	line(st.dim.Render(termtext.Printable(o.about)))
	line("")
	var text []string
	for _, l := range strings.Split(o.name, "\n") {
		text = append(text, strings.Split(wrap(termtext.Printable(l), max(10, width-4)), "\n")...)
	}
	if room := m.bgRoom(); len(text) > room {
		text = append(text[:room-1], "…")
	}
	for _, l := range text {
		line(l)
	}
	line("")
	if !b.ask {
		line(st.dim.Render(i18n.T("← to go back · x to stop · esc to close")))
		return
	}
	line(then)
	line(pointer(b.yes, i18n.T("Yes, stop it")))
	line(pointer(!b.yes, i18n.T("No, keep it")))
	line("")
	line(st.dim.Render(i18n.T("↑/↓ to choose · enter to confirm · esc to cancel")))
}
