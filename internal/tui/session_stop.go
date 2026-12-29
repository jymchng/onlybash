package tui

// /stop and /background with a prompt: a session's work ends, or goes on with
// one more instruction, and the terminal is free.

import (
	"context"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// StopSession ends a session's work and takes it off the background list. Its
// conversation is kept. What SessionEnd hooks have to say goes to w.
func StopSession(ctx context.Context, c *client.Client, s *core.Session, w io.Writer) error {
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": s.ID})
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.SessionID != s.ID || t.State.Terminal() {
			continue
		}
		if err := c.CancelTask(ctx, t.ID); err != nil {
			if client.IsConflict(err) {
				if now, readErr := c.GetTask(ctx, t.ID); readErr == nil && now.State.Terminal() {
					continue
				}
			}
			return err
		}
	}
	if err := endLoop(ctx, c, s.ID); err != nil {
		return err
	}
	if s.Background {
		if err := c.SetSessionBackground(ctx, s.ID, false, ""); err != nil {
			return err
		}
	}
	if s.Status != core.SessionPaused && s.Status != core.SessionStopped {
		if err := c.PauseSession(ctx, s.ID); err != nil {
			return err
		}
	}
	if len(tasks) > 0 {
		EndSession(ctx, c, s.ID, "", "other", 70*time.Second, w)
	}
	return nil
}

// endLoop takes back the next turn of a /loop that sets its own pace. Other
// reminders wait for the conversation to be opened again.
func endLoop(ctx context.Context, c *client.Client, id string) error {
	list, err := c.ListSchedules(ctx)
	if err != nil && !client.IsNotFound(err) { // a server without schedules
		return err
	}
	for _, v := range list {
		if v.SessionID == id && v.Reminder == core.ReminderWake {
			if err := c.DeleteSchedule(ctx, v.ID); err != nil && !client.IsNotFound(err) {
				return err
			}
		}
	}
	return nil
}

// stoppedMsg reports /stop. viewed: of a session opened from the agents hub.
type stoppedMsg struct {
	id, title, notes string
	viewed           bool
	err              error
}

// stopCommand runs /stop: this session's work ends and the terminal is free.
// /exit leaves it running.
func (m *model) stopCommand() tea.Cmd {
	c, id, title, viewed := m.opts.Client, m.sessionID, m.opts.SessionTitle, false
	if e := m.viewedEntry(); e != nil && e.HubSession {
		id, title, viewed = e.SessionID, e.Name, true
	}
	if id == "" || c == nil {
		m.sessionReply("/stop", i18n.T("Nothing to stop yet. /exit leaves."), true)
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		out := stoppedMsg{id: id, title: title, viewed: viewed}
		s, err := c.GetSession(ctx, id)
		if err == nil {
			var notes strings.Builder
			err = StopSession(ctx, c, s, &notes)
			out.notes = notes.String()
		}
		out.err = err
		return out
	}
}

// applyStopped leaves the stopped session: for the hub it was opened from, or
// for the shell.
func (m *model) applyStopped(msg *stoppedMsg) tea.Cmd {
	if msg.err != nil {
		m.sessionReply("/stop", i18n.T("Not stopped. ")+m.errText(msg.err, "/stop"), true)
		return nil
	}
	m.closeStream()
	if msg.viewed {
		return m.openAgentHub()
	}
	m.backgrounded = &BackgroundedError{SessionID: msg.id, Title: msg.title, Stopped: true, notes: msg.notes}
	return tea.Quit
}

// backgroundPrompt runs /background PROMPT: a running turn gets the prompt at
// its next step; without a turn it is the session's next one.
func (m *model) backgroundPrompt(prompt string) tea.Cmd {
	command := "/background " + prompt
	c, id, title := m.opts.Client, m.sessionID, m.opts.SessionTitle
	if c == nil {
		m.sessionReply(command, i18n.T("No server to send it to."), true)
		return nil
	}
	execution, meta := m.opts.turnExecution(), startMetadata(taskMetadata(&m.opts), m.startSource)
	turn := &client.TaskSubmit{Input: prompt, SessionID: id, Execution: &execution, Metadata: meta}
	if title == "" {
		title = m.pendingTitle
	}
	if title == "" && id == "" {
		title = titleFromPrompt(prompt)
	}
	if named := m.namedFiles(prompt); named != "" {
		meta[core.MetaNamedFiles] = named
	}
	mentions := m.fileMentions(prompt)
	if len(mentions) > 0 {
		meta[core.MetaFileMentions] = strings.Join(mentions, "\n")
	}
	for _, k := range []string{"skip_critical_rm", "no_approval_queue"} {
		delete(meta, k) // in the background it asks (PRD-075), and somebody may answer later
	}
	meta["unattended"], meta["interactive"] = "true", "true"
	agentID, running, taskID, mode := m.opts.AgentID, m.running, m.taskID, string(execution.PermissionMode)
	postID := m.nextPostID()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		failed := func(err error) tea.Msg { return commandResultMsg{label: "background", err: err} }
		posted := false
		if running && id != "" {
			var err error
			if posted, err = c.PostAndLeave(ctx, id, taskID, postID, prompt, mentions, strings.Split(meta[core.MetaNamedFiles], "\n")); err != nil {
				return failed(err)
			}
		}
		if id == "" {
			s, err := c.CreateProjectSession(ctx, agentID, meta[projectDirKey])
			if err != nil {
				return failed(err)
			}
			id, turn.SessionID = s.ID, s.ID
			if err := c.SetPermissionMode(ctx, id, mode); err != nil {
				return failed(err)
			}
		}
		if err := c.SetSessionBackground(ctx, id, true, title); err != nil {
			return failed(err)
		}
		if !posted {
			if _, err := c.SubmitTask(ctx, agentID, *turn, ""); err != nil {
				return failed(err)
			}
		}
		return backgroundedMsg{sessionID: id, title: title}
	}
}
