package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
)

// sideAnswerMsg carries the answer of /btw or /recap.
type sideAnswerMsg struct {
	at            int // where the pending reply is in the history
	command, text string
	err           error
}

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

// sideQuestion runs /btw and /recap: the question is answered from a
// throwaway copy of the conversation, with no tools, and neither the
// question nor the answer joins the conversation.
func (m *model) sideQuestion(command, question string) tea.Cmd {
	c, agentID, sessionID := m.opts.Client, m.opts.AgentID, m.sessionID
	if c == nil {
		m.sessionReply(command, "No server to ask.", true)
		return nil
	}
	execution := m.opts.turnExecution()
	md := taskMetadata(&m.opts)
	if md == nil {
		md = map[string]string{}
	}
	md["tools"] = "none"
	md["no_session_persistence"] = "true"
	ws, _ := os.Getwd()
	m.sessionReply(command, "asking aside…", false)
	at := len(m.history) - 2 // the command and its reply, replaced by the answer
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		side, err := copySession(ctx, c, agentID, ws, sessionID)
		if err != nil {
			return sideAnswerMsg{at: at, command: command, err: err}
		}
		ref, err := c.SubmitTask(ctx, agentID, client.TaskSubmit{Input: question, Execution: &execution, SessionID: side, Metadata: md}, "")
		if err != nil {
			return sideAnswerMsg{at: at, command: command, err: err}
		}
		for {
			t, err := c.GetTask(ctx, ref.TaskID)
			if err != nil {
				return sideAnswerMsg{at: at, command: command, err: err}
			}
			if t.State.Terminal() {
				res, err := c.Result(ctx, ref.TaskID)
				if err != nil {
					return sideAnswerMsg{at: at, command: command, err: err}
				}
				if res == nil || strings.TrimSpace(res.Output) == "" {
					return sideAnswerMsg{at: at, command: command, err: errs.Errorf("no answer (%s)", t.State)}
				}
				return sideAnswerMsg{at: at, command: command, text: strings.TrimSpace(res.Output)}
			}
			select {
			case <-ctx.Done():
				return sideAnswerMsg{at: at, command: command, err: ctx.Err()}
			case <-time.After(400 * time.Millisecond):
			}
		}
	}
}

// copySession makes a new project session holding the transcript of
// sessionID (none when it is empty) and returns its id.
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
		return "", err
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
			return "", err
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
		m.sessionReply(command, "Nothing to branch yet. Send a message first.", true)
		return nil
	}
	if m.running {
		m.sessionReply(command, "Wait for the turn to finish before branching.", true)
		return nil
	}
	c, agentID, from := m.opts.Client, m.opts.AgentID, m.sessionID
	title, known := strings.TrimSpace(args), m.opts.SessionTitle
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
		}
		return branchedMsg{from: from, to: to, title: title, err: err}
	}
}

// diffCommand runs /diff: the uncommitted changes of the project, as git
// sees them.
func (m *model) diffCommand() {
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", args...).CombinedOutput()
		return strings.TrimRight(string(out), "\n"), err
	}
	if _, err := git("rev-parse", "--is-inside-work-tree"); err != nil {
		m.sessionReply("/diff", "Not a git repository: nothing to diff.", false)
		return
	}
	if _, err := git("rev-parse", "--verify", "HEAD"); err != nil {
		m.sessionReply("/diff", "No commits yet. Nothing to diff against until the repo's first commit.", false)
		return
	}
	stat, err := git("diff", "HEAD", "--stat")
	if err != nil {
		m.sessionReply("/diff", stat, true)
		return
	}
	untracked, _ := git("ls-files", "--others", "--exclude-standard")
	if stat == "" && untracked == "" {
		m.sessionReply("/diff", "Working tree clean: no changes since the last commit.", false)
		return
	}
	text := "Uncommitted changes (git diff HEAD):"
	if stat != "" {
		text += "\n" + stat
	}
	if untracked != "" {
		files := strings.Split(untracked, "\n")
		if len(files) > 10 {
			files = append(files[:10], fmt.Sprintf("… and %d more", len(files)-10))
		}
		text += "\nUntracked: " + strings.Join(files, ", ")
	}
	if patch, _ := git("diff", "HEAD"); patch != "" {
		lines := strings.Split(patch, "\n")
		if len(lines) > 60 {
			lines = append(lines[:60], fmt.Sprintf("… %d more lines (git diff HEAD)", len(lines)-60))
		}
		text += "\n\n" + strings.Join(lines, "\n")
	}
	m.sessionReply("/diff", text, false)
}
