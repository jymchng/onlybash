package tui

import (
	"context"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
)

// sideAnswerMsg carries the answer of /btw or /recap.
type sideAnswerMsg struct {
	at            int // where the pending reply is in the history
	command, text string
	to            *sideExchange // of /btw's sheet, else nil
	err           error
}

// sideWait bounds a question asked aside.
const sideWait = 3 * time.Minute

// branchedMsg reports /branch: the conversation now goes on in a copy.
type branchedMsg struct {
	_               [0]func()
	from, to, title string
	err             error
}

// recapPrompt asks for Claude Code's /recap: where the conversation stands.
const recapPrompt = "In one or two sentences, recap this conversation for someone returning to it: what the task is and where it stands now. Reply with the recap only."

// initPrompt is /init's request. It names what to cover, not how to work.
const initPrompt = "Write an AGENTS.md at the root of this project for coding agents who will work in it: how to build, test and run it, how the code is laid out, and conventions that are not obvious from reading the code. If an AGENTS.md exists, improve it instead. Keep it short and specific to this project."

// sideQuestion runs /recap, and /btw where it has no sheet: the answer comes
// under the command.
func (m *model) sideQuestion(command, question string) tea.Cmd {
	if m.opts.Client == nil {
		m.sessionReply(command, i18n.T("No server to ask."), true)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), sideWait)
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
	c, agentID, sessionID := m.opts.Client, m.opts.AgentID, m.sessionID
	execution := m.opts.turnExecution()
	md := taskMetadata(&m.opts)
	if md == nil {
		md = map[string]string{}
	}
	md["tools"] = "none"
	md["no_session_persistence"] = "true"
	if sessionID != "" {
		md[core.MetaAsideOf] = sessionID
	}
	ws, _ := os.Getwd()
	return func() (string, error) {
		side, err := copySession(ctx, c, agentID, ws, sessionID)
		if side != "" {
			defer func() { // also when it failed or was given up; what it cost stays counted
				end, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
				defer stop()
				_ = c.DeleteSession(end, side)
			}()
		}
		if err != nil {
			return "", err
		}
		ref, err := c.SubmitTask(ctx, agentID, client.TaskSubmit{Input: question, Execution: &execution, SessionID: side, Metadata: md}, "")
		if err != nil {
			return "", err
		}
		for {
			t, err := c.GetTask(ctx, ref.TaskID)
			if err != nil {
				return "", err
			}
			if t.State.Terminal() {
				res, err := c.Result(ctx, ref.TaskID)
				if err != nil {
					return "", err
				}
				if res == nil || strings.TrimSpace(res.Output) == "" {
					return "", errs.Errorf("no answer (%s)", t.State)
				}
				return strings.TrimSpace(res.Output), nil
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(400 * time.Millisecond):
			}
		}
	}
}

// copySession makes a new project session holding the transcript of
// sessionID (none when it is empty) and returns its id, with an error too when
// it was made but not filled.
func copySession(ctx context.Context, c *client.Client, agentID, ws, sessionID string) (string, error) {
	created, err := c.CreateProjectSession(ctx, agentID, ws)
	if err != nil {
		return "", err
	}
	if sessionID == "" {
		return created.ID, nil
	}
	// The copy continues the same conversation, including its /model choice.
	carryModel(ctx, c, sessionID, created.ID)
	tr, err := c.Transcript(ctx, sessionID)
	if err != nil {
		return created.ID, err
	}
	raw, _ := tr["entries"].([]any)
	var entries []map[string]any
	for _, v := range raw {
		if e, ok := v.(map[string]any); ok {
			entries = append(entries, e)
		}
	}
	if entries = finishedSteps(entries); len(entries) > 0 {
		if err := c.CopyTranscript(ctx, sessionID, created.ID, entries); err != nil {
			return created.ID, err
		}
	}
	return created.ID, nil
}

// finishedSteps leaves out the step a running turn is in: a model takes no
// tool call without its result.
func finishedSteps(entries []map[string]any) []map[string]any {
	done := map[any]bool{}
	for i := len(entries) - 1; i >= 0; i-- {
		switch e := entries[i]; e["role"] {
		case "tool":
			done[e["tool_call_id"]] = true
		case "assistant":
			calls, _ := e["tool_calls"].([]any)
			for _, c := range calls {
				if call, _ := c.(map[string]any); !done[call["id"]] {
					return entries[:i]
				}
			}
			return entries
		}
	}
	return entries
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
		to, err := copySession(ctx, c, agentID, ws, from)
		if err == nil {
			err = c.RenameSession(ctx, to, title)
			_ = c.MarkBranch(ctx, to, from, mode) // for /subtask before its first turn; an older daemon refuses it
		}
		return branchedMsg{from: from, to: to, title: title, err: err}
	}
}
