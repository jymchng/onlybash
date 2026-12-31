package tui

import (
	"context"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
)

// sideAnswerMsg carries the answer of /btw or /recap.
type sideAnswerMsg struct {
	at            int // where the pending reply is in the history
	command, text string
	to            *sideExchange // of /btw's sheet, else nil
	err           error
}

// branchedMsg reports /branch: the conversation now goes on in a copy.
type branchedMsg struct {
	_               [0]func()
	from, to, title string
	err             error
}

// initPrompt is /init's request. It names what to cover, not how to work.
const initPrompt = "Write an AGENTS.md at the root of this project for coding agents who will work in it: how to build, test and run it, how the code is laid out, and conventions that are not obvious from reading the code. If an AGENTS.md exists, improve it instead. Keep it short and specific to this project."

// sideQuestion runs /recap, and /btw where it has no sheet: the answer comes
// under the command.
func (m *model) sideQuestion(command, question string) tea.Cmd {
	if m.opts.Client == nil {
		m.sessionReply(command, i18n.T("No server to ask."), true)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), client.AsideWait)
	ask := m.answerAside(ctx, question)
	m.sessionReply(command, i18n.T("asking aside…"), false)
	at := len(m.history) - 2 // the command and its reply, replaced by the answer
	return func() tea.Msg {
		defer cancel()
		text, err := ask()
		return sideAnswerMsg{at: at, command: command, text: text, err: err}
	}
}

// answerAside has a question answered from a throwaway copy of the conversation,
// with no tools; neither the question nor the answer joins the conversation.
func (m *model) answerAside(ctx context.Context, question string) func() (string, error) {
	in := &client.SideQuestion{Agent: m.opts.AgentID, Session: m.sessionID, Question: question, Execution: m.opts.turnExecution(), Metadata: taskMetadata(&m.opts)}
	in.Dir, _ = os.Getwd()
	c := m.opts.Client
	return func() (string, error) { return c.AskAside(ctx, in) }
}

// branchCommand runs /branch [name]: the conversation so far
// is copied to a new session, which this terminal goes on in; the original
// stays as it was.
func (m *model) branchCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/branch " + args)
	if m.sessionID == "" || m.opts.Client == nil {
		m.sessionReply(command, i18n.T("Nothing to branch yet. Send a message first."), true)
		return nil
	}
	if m.running {
		m.sessionReply(command, i18n.T("Wait for the turn to finish before branching."), true)
		return nil
	}
	c, agentID, from := m.opts.Client, m.opts.AgentID, m.sessionID
	title, known := strings.TrimSpace(args), m.opts.SessionTitle
	mode := m.opts.Permission
	ws, _ := os.Getwd()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if title == "" {
			if known == "" {
				if s, err := c.GetSession(ctx, from); err == nil {
					known = s.Title
				}
			}
			title = firstNonEmptyStr(known, "Conversation") + " (Branch)"
		}
		to, err := c.CopyConversation(ctx, agentID, ws, from)
		if err == nil {
			err = c.RenameSession(ctx, to, title)
			_ = c.MarkBranch(ctx, to, from, mode) // for /subtask before its first turn; an older daemon refuses it
		}
		return branchedMsg{from: from, to: to, title: title, err: err}
	}
}
