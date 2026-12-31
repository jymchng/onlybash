package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/teamtask"
)

// maxDelegationBytes caps the text handed back from a child agent so a large
// answer cannot blow the parent's working memory.
const maxDelegationBytes = 64 * 1024

// transcriptArgs is the argument object for the transcript tool. Which fields
// are used depends on the action.
type transcriptArgs struct {
	Action   string            `json:"action"`
	Content  string            `json:"content,omitempty"`
	Role     string            `json:"role,omitempty"`
	Entries  []TranscriptEntry `json:"entries,omitempty"`
	MaxBytes int               `json:"max_bytes,omitempty"`
}

// taskArgs is the argument object for the task delegation tool.
type taskArgs struct {
	_               [0]func()
	AgentID         string `json:"agent_id"`
	Input           string `json:"input"`
	Description     string `json:"description,omitempty"`
	Wait            *bool  `json:"wait,omitempty"`
	RunInBackground bool   `json:"run_in_background,omitempty"`
	Isolation       string `json:"isolation,omitempty"`
	Effort          string `json:"effort,omitempty"`
	Model           string `json:"model,omitempty"`
	Name            string `json:"name,omitempty"`
}

// finishArgs is the argument object for the guided-mode finish tool.
type finishArgs struct {
	Answer string `json:"answer"`
}

// transcriptTool lets the model read and rewrite its own working memory.
func (e *EngineImpl) transcriptTool(cfg *Config, tr *Transcript) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "transcript",
			Description: transcriptDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "view reads it back, append adds a note, replace rewrites it, prune shrinks it to max_bytes.",
						"enum":        []string{"append", "replace", "prune", "view"},
					},
					"content":   stringSchema("For append: the note text to add."),
					"role":      stringSchema("For append: role to record (system, user, assistant or tool). Defaults to assistant."),
					"entries":   map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"role": stringSchema("system, user, assistant or tool"), "content": stringSchema("The text.")}}, "description": "For replace: the full new list of entries."},
					"max_bytes": map[string]any{"type": "integer", "description": "For prune: keep the encoded transcript at or below this many bytes."},
				},
				"required": []string{"action"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args transcriptArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			switch args.Action {
			case "append":
				if args.Content == "" {
					return errorResult("content is required for append")
				}
				role := args.Role
				if role == "" {
					role = model.RoleAssistant
				}
				tr.Append(TranscriptEntry{
					Role:      role,
					Content:   args.Content,
					Timestamp: e.now(cfg),
				})
				if err := tr.Save(); err != nil {
					return errorResult("cannot save transcript: %v", err)
				}
				e.emit(cfg, "memory.updated", map[string]any{"action": "append", "entries": tr.Len()})
				return toolResult{Data: map[string]any{"action": "append", "entries": tr.Len(), "bytes": tr.Size()}}
			case "replace":
				if args.Entries == nil {
					return errorResult("entries is required for replace; send an empty array to clear the transcript")
				}
				for i := range args.Entries {
					// Rewritten entries are not what the provider sent.
					args.Entries[i].Reasoning = nil
				}
				if err := tr.Replace(args.Entries); err != nil {
					return errorResult("cannot save transcript: %v", err)
				}
				e.emit(cfg, "memory.updated", map[string]any{"action": "replace", "entries": tr.Len()})
				return toolResult{Data: map[string]any{"action": "replace", "entries": tr.Len(), "bytes": tr.Size()}}
			case "prune":
				maxBytes := args.MaxBytes
				if maxBytes <= 0 {
					maxBytes = 32 * 1024
				}
				before := tr.Len()
				if err := tr.Prune(maxBytes); err != nil {
					return errorResult("cannot prune transcript: %v", err)
				}
				if err := tr.Save(); err != nil {
					return errorResult("cannot save transcript: %v", err)
				}
				e.emit(cfg, "memory.updated", map[string]any{"action": "prune", "entries": tr.Len(), "max_bytes": maxBytes})
				return toolResult{Data: map[string]any{
					"action":  "prune",
					"removed": before - tr.Len(),
					"entries": tr.Len(),
					"bytes":   tr.Size(),
				}}
			case "view":
				content, omitted := truncateOutput(renderTranscript(tr), e.toolOutputBudget(cfg), "transcript")
				return toolResult{Data: map[string]any{
					"action":        "view",
					"entries":       tr.Len(),
					"content":       content,
					"bytes_omitted": omitted,
				}}
			default:
				return errorResult("unknown transcript action %q (want append, replace, prune or view)", args.Action)
			}
		},
	}
}

// renderTranscript renders entries as a compact, readable text log.
func renderTranscript(tr *Transcript) string {
	var b []byte
	for _, entry := range tr.Entries() {
		b = append(b, '[')
		b = append(b, entry.Role...)
		b = append(b, "] "...)
		b = append(b, entry.Content...)
		for _, call := range entry.ToolCalls {
			b = append(b, fmt.Sprintf("\n  -> %s(%s)", call.Name, call.Arguments)...)
		}
		if entry.ToolCallID != "" {
			b = append(b, fmt.Sprintf(" (result for %s)", entry.ToolCallID)...)
		}
		b = append(b, '\n')
	}
	return string(b)
}

// taskTool delegates a subtask to another agent through the Delegator.
func (e *EngineImpl) taskTool(cfg *Config) tool {
	description := taskDescription
	if cfg.TaskAgents != "" {
		description += taskAgentsIntro + cfg.TaskAgents
	}
	leads := cfg.Team != nil && cfg.Team.Me == teamtask.Lead && cfg.Task != nil && cfg.Task.Metadata["interactive"] == "true"
	if leads {
		description += teammateDescription
	}
	t := tool{
		schema: model.ToolSchema{
			Name:        "task",
			Description: description,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"agent_id":    stringSchema("Who does the work: an existing agent's id or name, or a short descriptive name (e.g. \"explorer\") for a new subagent. Not a session id: message sessions with send_message."),
					"input":       stringSchema("The whole task for the subagent. It does not see your conversation: include the goal, the context and findings it needs, constraints, and the form of answer you want."),
					"description": stringSchema("Short (3-5 word) label for the subtask, shown to the operator while the child works."),
					"isolation":   map[string]any{"type": "string", "enum": []string{"worktree", "none"}, "description": "worktree (the default in a git repository): the child works in its own git worktree of the project on its own branch, so parallel agents do not collide; an unchanged worktree is removed, otherwise you are told its path and branch. none: the child works in your folder."},
					"effort":      stringSchema("The subagent's reasoning effort: low, medium, high, xhigh, max, or the word the user gave. Only when the user asked for a level."),
					"model":       stringSchema("The model it runs on: haiku, sonnet, opus or fable, or the id of a model. Leave it out, and it is its agent file's or yours. Name a cheaper one for simple work; one that costs more than yours only when the user asked for it."),
				},
				"required": []string{"agent_id", "input"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args taskArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if args.AgentID == "" {
				return errorResult("agent_id is required")
			}
			if args.Input == "" {
				return errorResult("input is required")
			}
			if r := cfg.noAgentYet(); r != nil {
				return *r
			}
			if cfg.batch != nil {
				args.Isolation = "worktree"
			}
			if r := e.permitAgent(ctx, cfg, args.AgentID, args.Input); r != nil {
				return *r
			}
			// Every subagent runs in the background (owner's rule): the call
			// returns at once, the agent works on, and its answer arrives as
			// a task notification. wait and run_in_background are still
			// accepted from older prompts and ignored.
			wait := false
			if args.Isolation != "" && args.Isolation != "worktree" && args.Isolation != "none" {
				return errorResult("isolation must be \"worktree\" or \"none\"")
			}
			if args.Effort != "" {
				level, _ := model.ReadEffort(args.Effort)
				if level == "" {
					return errorResult("effort %q: %s", args.Effort, model.EffortProblem(args.Effort))
				}
				args.Effort = level
			}
			opts := DelegationOptions{Model: args.Model, Effort: args.Effort, TurnEffort: cfg.effort, Description: args.Description, Background: !wait, ToolCallID: toolCallIDFrom(ctx), Isolation: args.Isolation}
			if leads && args.Isolation == "" {
				opts.Teammate = args.Name
			}
			leave := func() {}
			if p, ok := e.delegator.(Placer); ok && opts.Teammate == "" {
				var err error
				if leave, err = p.Place(ctx); err != nil {
					return errorResult("%v", err)
				}
				opts.Placed = true
			}
			ctx = WithDelegationOptions(ctx, opts)
			if !wait {
				sid := ""
				if cfg.Session != nil {
					sid = cfg.Session.ID
				}
				run := func(bg context.Context) (string, error) {
					defer leave()
					return e.delegator.Delegate(bg, args.AgentID, args.Input)
				}
				if opts.Teammate != "" {
					cfg.Shells.inBackground(ctx, sid, run, func(answer string, err error) {
						cfg.Shells.TeammateIdle(sid, opts.Teammate, answer, err)
					})
				} else {
					cfg.Shells.InBackground(ctx, sid, args.Description, args.AgentID, run)
				}
				return toolResult{Data: map[string]any{
					"agent_id": args.AgentID,
					"status":   "dispatched",
					"waited":   false,
					"message":  "It works in the background, and its answer will wake you. Do not start it again.",
				}}
			}
			defer leave()
			answer, err := e.delegator.Delegate(ctx, args.AgentID, args.Input)
			if err != nil {
				return errorResult("delegation to %s failed: %v", args.AgentID, err)
			}
			capped, omitted := agentReport(answer)
			data := map[string]any{
				"agent_id": args.AgentID,
				"status":   "completed",
				"answer":   capped,
			}
			if omitted > 0 {
				data["answer_bytes_omitted"] = omitted
			}
			return toolResult{Data: data}
		},
	}
	if leads {
		t.schema.Parameters["properties"].(map[string]any)["name"] = stringSchema("Makes the agent a teammate of this name, which others write to. Not with isolation.")
	}
	return t
}

// finishTool is only registered in guided mode: it ends the run with an answer.
func (e *EngineImpl) finishTool() tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "finish",
			Description: "End the run with the final answer. Use it when the task is done or can go no further; the answer is what the requester sees.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"answer": stringSchema("The final answer: what was done, the result, and anything still open."),
				},
				"required": []string{"answer"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args finishArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			return toolResult{Data: map[string]any{"finished": true, "answer": args.Answer}}
		},
	}
}

// now returns the run clock, defaulting to UTC wall time.
func (e *EngineImpl) now(cfg *Config) time.Time {
	if cfg != nil && cfg.Clock != nil {
		return cfg.Clock().UTC()
	}
	return core.Now()
}

// stopwatch measures from now on. The times of now() have no monotonic
// reading (UTC drops it), so their difference is wrong, even below 0, when
// the computer's clock is set in between, as a virtual machine's often is.
func (e *EngineImpl) stopwatch(cfg *Config) func() time.Duration {
	if cfg != nil && cfg.Clock != nil {
		start := cfg.Clock()
		return func() time.Duration { return max(0, cfg.Clock().Sub(start)) }
	}
	start := time.Now()
	return func() time.Duration { return max(0, time.Since(start)) }
}

// transcriptRef returns a file:// URI for the transcript.
func transcriptRef(path string) string {
	if path == "" {
		return ""
	}
	return "file://" + path
}

// ensureTranscriptFile creates an empty transcript so external readers always
// find the file. It does not wait for the disk: there is nothing in it to
// lose, and the prompt is saved with Save just after. When the file cannot be
// made, Save says so, or keeps the transcript until it can be.
func ensureTranscriptFile(tr *Transcript) error {
	path := tr.Path()
	if path == "" || tr.unsaved.exists(path) {
		return nil
	}
	if createTranscriptFile(path) != nil {
		return tr.Save()
	}
	return nil
}

// createTranscriptFile makes the file of an empty transcript, unless another
// turn of the conversation was first.
func createTranscriptFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	defer lockTranscript(path)()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(transcriptHead + transcriptEmpty)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path) // a full disk took only a part of it
	}
	return err
}

// agentRow is what a person sees of agentNotice.
func agentRow(desc, agentID string, err error) core.Notice {
	name := fmt.Sprintf("Agent %q", cmp.Or(desc, agentID))
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, ErrCancelled):
		return core.Notice{Text: name + " was stopped", State: "stopped"}
	case err != nil:
		return core.Notice{Text: name + " failed", State: "failed"}
	}
	return core.Notice{Text: name + " finished", State: "completed"}
}

// AgentFailedHead begins the notice of a background agent that failed.
func AgentFailedHead(desc, agentID string) string {
	return fmt.Sprintf("Background agent %q (%s) failed: ", cmp.Or(desc, agentID), agentID)
}

// AgentLost tells a session of an agent that a daemon was to start when it died.
func (r *Shells) AgentLost(sessionID, desc, agentID string) {
	err := errors.New("it never started, because the daemon stopped first. None of its work was done. Start it again if it is still needed")
	r.Notify(sessionID, agentNotice(desc, agentID, "", err), agentRow(desc, agentID, err))
}

// AgentInterrupted tells a session of an agent that was at work when the daemon
// stopped. to is the agent's session, taskID the turn that was cut short.
func (r *Shells) AgentInterrupted(sessionID, desc, agentID, teammate, to, taskID string) {
	head, name := AgentFailedHead(desc, agentID), fmt.Sprintf("Agent %q", cmp.Or(desc, agentID))
	if teammate != "" {
		name = fmt.Sprintf("Teammate %q", teammate)
		head = name + " failed: "
	}
	text := head + "the daemon stopped while it was at work (task " + taskID + "). What it had done by then is still there; the rest is not done, and no answer will come."
	if teammate != "" {
		text += " The team ended with the daemon, so the name no longer reaches it."
	}
	text += fmt.Sprintf("\n\nIt keeps its context: send_message to=%q has it go on. Ask it to send you a message with its result when it is done.", to)
	r.Notify(sessionID, text, core.Notice{Text: name + " was interrupted: the daemon stopped", State: "stopped"})
}

// agentNotice tells the parent that a background agent finished, with its
// answer, as Claude Code's task notification does.
func agentNotice(desc, agentID, answer string, err error) string {
	name := cmp.Or(desc, agentID)
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrCancelled) {
		// What follows the cause is where its changes are.
		_, left, _ := strings.Cut(err.Error(), "\n\n")
		return strings.TrimSpace(fmt.Sprintf("Background agent %q (%s) was stopped before it was done, so there is no answer.\n\n%s", name, agentID, left))
	}
	if err != nil {
		return AgentFailedHead(desc, agentID) + err.Error()
	}
	capped, _ := agentReport(answer)
	return fmt.Sprintf("Background agent %q (%s) finished. Its answer:\n%s", name, agentID, capped)
}
