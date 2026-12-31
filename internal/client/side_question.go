package client

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// AsideWait bounds a question asked aside.
const AsideWait = 3 * time.Minute

// RecapPrompt asks for Claude Code's /recap: where the conversation stands.
const RecapPrompt = "In one or two sentences, recap this conversation for someone returning to it: what the task is and where it stands now. Reply with the recap only."

// SideQuestion is what a side question runs with. Metadata is the conversation's,
// Execution has the permission mode that it is in now.
type SideQuestion struct {
	Agent, Dir, Session, Question string
	Execution                     core.ExecutionConfig
	Metadata                      map[string]string
}

// NoAnswer is a side question whose turn ended without a text.
type NoAnswer struct {
	State core.TaskState
	Why   string // of a turn that failed
}

func (e *NoAnswer) Error() string {
	if e.Why != "" {
		return "no answer: " + e.Why
	}
	return fmt.Sprintf("no answer (%s)", e.State)
}

// AskAside has a question answered from a throwaway copy of the conversation,
// with no tools; neither the question nor the answer joins the conversation.
func (c *Client) AskAside(ctx context.Context, in *SideQuestion) (string, error) {
	md := map[string]string{}
	for k, v := range in.Metadata {
		md[k] = v
	}
	md["tools"] = "none"
	md["agent_tools"] = "none" // "tools" does not speak of those of MCP servers
	md["no_session_persistence"] = "true"
	if in.Session != "" {
		md[core.MetaAsideOf] = in.Session // whose cost and budget it counts for
	}
	side, err := c.CopyConversation(ctx, in.Agent, in.Dir, in.Session)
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
	ref, err := c.SubmitTask(ctx, in.Agent, TaskSubmit{Input: in.Question, Execution: &in.Execution, SessionID: side, Metadata: md}, "")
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
				return "", &NoAnswer{State: t.State, Why: t.Error}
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

// CopyConversation makes a new project session holding the transcript of
// session (none when it is empty) and returns its id, with an error too when
// it was made but not filled.
func (c *Client) CopyConversation(ctx context.Context, agent, dir, session string) (string, error) {
	created, err := c.CreateProjectSession(ctx, agent, dir)
	if err != nil {
		return "", err
	}
	if session == "" {
		return created.ID, nil
	}
	c.CarryModel(ctx, session, created.ID) // the copy continues the same conversation, including its /model choice
	tr, err := c.Transcript(ctx, session)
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
		if err := c.CopyTranscript(ctx, session, created.ID, entries); err != nil {
			return created.ID, err
		}
	}
	return created.ID, nil
}

// CarryModel gives a session the /model choice of another.
func (c *Client) CarryModel(ctx context.Context, from, to string) {
	if from == "" {
		return
	}
	if s, err := c.GetSession(ctx, from); err == nil && (s.Model != "" || s.Provider != "") {
		_ = c.SetSessionModel(ctx, to, s.Model, s.Provider)
	}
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
