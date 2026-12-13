package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

func (m *model) enqueue(text string) {
	m.queued = append(m.queued, text)
	m.input.Reset()
	m.pasteHead = nil
	m.menuOpen = false
	m.queuePlaceholder()
}
func (m *model) queuePlaceholder() {
	m.input.Placeholder = defaultPlaceholder
	if len(m.queued) > 0 {
		m.input.Placeholder = "Press up to edit queued messages"
	}
}

// immediateCommands run at once while a turn is running, as Claude Code's
// "immediate" commands do: they open a panel or picker, show information, or
// change a setting the next turn reads, and none of them starts a turn or
// rewrites the conversation. Everything else (/clear, /compact, /rewind,
// /resume, /branch, /init, skills, prompts) waits in the queue.
var immediateCommands = map[string]bool{
	"/help": true, "/model": true, "/status": true, "/config": true,
	"/usage": true, "/cost": true, "/context": true, "/effort": true,
	"/mcp": true, "/memory": true, "/skills": true, "/tasks": true,
	"/doctor": true, "/keybindings": true, "/statusline": true,
	"/theme": true, "/color": true, "/permissions": true,
	"/allowed-tools": true, "/diff": true, "/copy": true, "/btw": true,
	"/autocompact": true, "/rename": true, "/export": true,
	"/quit": true, "/exit": true,
}

func immediateCommand(name string) bool { return immediateCommands[name] }

type queueCancelError struct {
	task string
	err  error
}

// Cancel the server task and let its terminal event release the queue.
func (m *model) cancelForQueue() tea.Cmd {
	if m.cancelRequested || !m.sendNow || m.taskID == "" || m.sessionID == "" || m.opts.Client == nil {
		return nil
	}
	m.cancelRequested = true
	id, c := m.taskID, m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := c.CancelTask(ctx, id); err != nil {
			return queueCancelError{id, err}
		}
		return nil
	}
}

func (m model) canDrainQueue() bool {
	return len(m.queued) > 0 && !m.running && !m.compacting && !m.shellRunning && m.question == nil && m.overlay == nil && m.picker == nil && m.memoryPanel == nil && m.skillsPanel == nil && m.info == nil && m.mcpPanel == nil && m.autocompact == nil && m.bg == nil
}

type advanceQueue struct{}

func (m *model) dispatchQueued() tea.Cmd {
	text := m.queued[0]
	m.queued = m.queued[1:]
	m.queuePlaceholder()
	if name, args, ok := m.slashLine(text); ok {
		cmd := m.execCommandArgs(name, args)
		if !m.canDrainQueue() {
			return cmd
		}
		return tea.Sequence(cmd, func() tea.Msg { return advanceQueue{} })
	}
	if strings.HasPrefix(text, "!") && len(text) > 1 {
		return m.startShell(strings.TrimSpace(text[1:]))
	}
	m.addPrompt(text)
	if m.goal != nil {
		m.goal.paused = false
	}
	m.startTurn()
	return m.submit(text)
}

// postedMsg is a prompt handed to the running turn, awaiting its
// user.message event.
type postedMsg struct {
	id, text string
}

// postResultMsg reports whether the running turn took a posted prompt.
type postResultMsg struct {
	id string
	ok bool
}

// postToTurn hands the prompt just queued to the running turn, which reads
// it at its next tool boundary, as Claude Code. Commands, shell lines and
// prompts while compacting stay in the local queue and go after the turn.
func (m *model) postToTurn(text string) tea.Cmd {
	c, sid := m.opts.Client, m.sessionID
	if c == nil || sid == "" || !m.running || m.compacting || strings.HasPrefix(text, "!") {
		return nil
	}
	if _, _, ok := m.slashLine(text); ok {
		return nil
	}
	n := len(m.queued)
	if n == 0 || m.queued[n-1] != text {
		return nil
	}
	m.queued = m.queued[:n-1]
	m.postSeq++
	id := fmt.Sprintf("msg_tui_%d_%d", time.Now().UnixNano(), m.postSeq)
	m.posted = append(m.posted, postedMsg{id: id, text: text})
	m.queuePlaceholder()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ok, err := c.PostMessage(ctx, sid, id, text)
		return postResultMsg{id: id, ok: ok && err == nil}
	}
}

// applyPostResult puts a prompt the turn refused back in the queue.
func (m *model) applyPostResult(msg postResultMsg) {
	if msg.ok {
		return
	}
	for i, p := range m.posted {
		if p.id == msg.id {
			m.posted = append(m.posted[:i:i], m.posted[i+1:]...)
			m.queued = append([]string{p.text}, m.queued...)
			m.queuePlaceholder()
			return
		}
	}
}

// applyUserMessage moves prompts the turn read into the conversation.
func (m *model) applyUserMessage(ev *core.Event) {
	ids := anyStrings(ev.Data["ids"])
	texts := anyStrings(ev.Data["texts"])
	m.flushAnswer()
	for i, id := range ids {
		text := ""
		if i < len(texts) {
			text = texts[i]
		}
		for j, p := range m.posted {
			if p.id == id {
				text = p.text
				m.posted = append(m.posted[:j:j], m.posted[j+1:]...)
				break
			}
		}
		if text != "" {
			m.addPrompt(text)
		}
	}
	m.queuePlaceholder()
}

// reclaimPosted returns prompts an ended turn never read to the front of
// the queue, which sends them as the next turn (the daemon dropped them).
func (m *model) reclaimPosted() {
	if m.running || len(m.posted) == 0 {
		return
	}
	texts := make([]string, 0, len(m.posted)+len(m.queued))
	for _, p := range m.posted {
		texts = append(texts, p.text)
	}
	m.queued = append(texts, m.queued...)
	m.posted = nil
	m.queuePlaceholder()
}

// queuedTexts is what the queue block shows: posted prompts, then queued.
func (m model) queuedTexts() []string {
	out := make([]string, 0, len(m.posted)+len(m.queued))
	for _, p := range m.posted {
		out = append(out, p.text)
	}
	return append(out, m.queued...)
}
