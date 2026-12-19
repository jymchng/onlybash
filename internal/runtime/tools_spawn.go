package runtime

// spawn_session and session_status (PRDs 009 and 010): start a top-level
// background session on this daemon, then follow, read and stop it. A
// spawned session is an independent conversation, the same as one started
// with `onlybash --bg`: it is listed in the agents hub, can be attached and
// resumed, and takes nothing from the run that started it except a record
// of who did.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// SpawnRequest is one spawn_session call.
type SpawnRequest struct {
	Prompt         string `json:"prompt"`
	Name           string `json:"name,omitempty"`
	ProjectDir     string `json:"project_dir,omitempty"`
	Model          string `json:"model,omitempty"`
	Effort         string `json:"effort,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	Isolation      string `json:"isolation,omitempty"`
	Host           string `json:"host,omitempty"`
	// Notify asks for a notice when one of the session's turns ends
	// (default true; the tool decodes a missing field as true).
	Notify     bool   `json:"notify"`
	ToolCallID string `json:"-"`
}

// SpawnResult is what spawn_session returns.
type SpawnResult struct {
	SessionID  string `json:"session_id"`
	TaskID     string `json:"task_id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	ProjectDir string `json:"project_dir"`
	Status     string `json:"status"` // "started"
	Worktree   string `json:"worktree,omitempty"`
	// Existing is true when a retried tool call found the session its
	// first attempt started.
	Existing bool `json:"existing,omitempty"`
}

// SpawnedSession is a spawned session's state as session_status reports it.
type SpawnedSession struct {
	SessionID     string    `json:"session_id"`
	Name          string    `json:"name"`
	Host          string    `json:"host"`
	ProjectDir    string    `json:"project_dir,omitempty"`
	Status        string    `json:"status"` // running, idle, stopped or failed
	CurrentTask   string    `json:"current_task,omitempty"`
	LastTaskState string    `json:"last_task_state,omitempty"`
	Turns         int       `json:"turns"`
	Tokens        int64     `json:"tokens"`
	CostUSD       float64   `json:"cost_usd"`
	StartedAt     time.Time `json:"started_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	SpawnedBy     string    `json:"spawned_by,omitempty"`
}

// SessionSpawner starts and controls sessions for spawn_session and
// session_status; the server provides it. Status, Output and Stop refuse
// sessions this run's conversation did not spawn.
type SessionSpawner interface {
	Spawn(ctx context.Context, req SpawnRequest) (*SpawnResult, error)
	Status(ctx context.Context, session string) (*SpawnedSession, error)
	Output(ctx context.Context, session string, limit int) (map[string]any, error)
	Stop(ctx context.Context, session string) (*SpawnedSession, error)
	List(ctx context.Context) ([]SpawnedSession, error)
}

const (
	defaultOutputEntries = 20
	maxOutputEntries     = 200
)

const spawnSessionDescription = "Start a new OnlyBash session that runs in the background on this machine, with its own conversation, and return at once.\n" +
	"- A session is independent: it keeps running after this turn, the user sees it in the agents hub and can attach to it (`onlybash attach <name>`), continue it and resume it. It does not see this conversation, so the prompt must stand on its own: say what to do, where, and what done looks like.\n" +
	"- Use the task tool instead for work whose answer you need in this conversation; use spawn_session for work that should go on by itself, in another folder or with another model.\n" +
	"- When one of its turns ends you get a notice with its outcome (unless notify is false). Message it with send_message, read its state or recent output with session_status, stop it with session_status action=stop.\n" +
	"- The session works in project_dir (default: this project) under that folder's own settings and the permission mode you name (default: the project's default mode); it gets none of your permissions."

const sessionStatusDescription = "Follow the sessions you started with spawn_session, without disturbing them.\n" +
	"- action=status (default): its state (running, idle, stopped, failed), turns, tokens and cost.\n" +
	"- action=output: its latest transcript entries (limit, default 20, at most 200).\n" +
	"- action=stop: cancel its running turn; the conversation is kept and can be continued.\n" +
	"- action=list: every session this conversation started.\n" +
	"Only sessions started from this conversation can be read or stopped."

func spawnSessionTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "spawn_session",
			Description: spawnSessionDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt":          stringSchema("The session's first message. It must stand on its own: the session does not see this conversation."),
					"name":            stringSchema("A short name for the session, shown in the agents hub and used by `onlybash attach <name>`."),
					"project_dir":     stringSchema("The folder the session works in: absolute, ~/…, or relative to this project. It must exist. Default: this project."),
					"model":           stringSchema("Model for the session (\"model\" or \"provider/model\"). Default: the daemon's default model."),
					"effort":          map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "xhigh", "max"}, "description": "Reasoning effort for the session."},
					"permission_mode": map[string]any{"type": "string", "enum": []string{"auto", "manual", "acceptEdits", "plan", "dontAsk", "bypassPermissions"}, "description": "The session's permission mode. Default: the project's default mode, as for any new session."},
					"isolation":       map[string]any{"type": "string", "enum": []string{"none", "worktree"}, "description": "worktree: the session works in its own git worktree of project_dir. Default: none."},
					"notify":          map[string]any{"type": "boolean", "description": "Get a notice when one of the session's turns ends (default true)."},
				},
				"required": []string{"prompt"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			req := SpawnRequest{Notify: true}
			if err := decodeArgs(raw, &req); err != nil {
				return errorResult("%v", err)
			}
			req.Prompt = strings.TrimSpace(req.Prompt)
			if req.Prompt == "" {
				return errorResult("prompt is required")
			}
			if req.Host != "" && req.Host != "local" {
				return errorResult("host %q: sessions on other machines are not available yet; leave host out to start the session here", req.Host)
			}
			req.Host = ""
			req.ToolCallID = toolCallIDFrom(ctx)
			res, err := cfg.Spawner.Spawn(ctx, req)
			if err != nil {
				return errorResult("%v", err)
			}
			attach := res.Name
			if attach == "" {
				attach = res.SessionID
			}
			data := map[string]any{
				"session_id":  res.SessionID,
				"task_id":     res.TaskID,
				"name":        res.Name,
				"host":        "local",
				"project_dir": res.ProjectDir,
				"status":      res.Status,
				"attach":      "onlybash attach " + attach,
			}
			if res.Worktree != "" {
				data["worktree"] = res.Worktree
			}
			if res.Existing {
				data["existing"] = true
			}
			return toolResult{Data: data}
		},
	}
}

type sessionStatusArgs struct {
	SessionID string `json:"session_id"`
	Action    string `json:"action"`
	Limit     int    `json:"limit"`
}

func sessionStatusTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "session_status",
			Description: sessionStatusDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"session_id": stringSchema("The session's id or name, as spawn_session returned it. Not needed for action=list."),
					"action":     map[string]any{"type": "string", "enum": []string{"status", "output", "stop", "list"}, "description": "What to do (default status)."},
					"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": maxOutputEntries, "description": "action=output: how many of the latest entries (default 20)."},
				},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args sessionStatusArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			action := strings.ToLower(strings.TrimSpace(args.Action))
			if action == "" {
				action = "status"
			}
			session := strings.TrimSpace(args.SessionID)
			if action != "list" && session == "" {
				return errorResult("session_id is required for action=%s; call with action=list to see your sessions", action)
			}
			switch action {
			case "list":
				list, err := cfg.Spawner.List(ctx)
				if err != nil {
					return errorResult("%v", err)
				}
				if list == nil {
					list = []SpawnedSession{}
				}
				return toolResult{Data: map[string]any{"sessions": list, "count": len(list)}}
			case "status", "stop":
				var (
					st  *SpawnedSession
					err error
				)
				if action == "stop" {
					st, err = cfg.Spawner.Stop(ctx, session)
				} else {
					st, err = cfg.Spawner.Status(ctx, session)
				}
				if err != nil {
					return errorResult("%v", err)
				}
				return toolResult{Data: map[string]any{"action": action, "session": st}}
			case "output":
				limit := args.Limit
				if limit <= 0 {
					limit = defaultOutputEntries
				}
				limit = min(limit, maxOutputEntries)
				out, err := cfg.Spawner.Output(ctx, session, limit)
				if err != nil {
					return errorResult("%v", err)
				}
				if out == nil {
					out = map[string]any{}
				}
				out["action"] = action
				return toolResult{Data: out}
			default:
				return errorResult("unknown action %q: use status, output, stop or list", args.Action)
			}
		},
	}
}

// spawnSummary is spawn_session's result line: Started "demo" (ses_…) ·
// onlybash attach demo.
func spawnSummary(data map[string]any) string {
	id, _ := data["session_id"].(string)
	name, _ := data["name"].(string)
	attach, _ := data["attach"].(string)
	label := id
	if name != "" {
		label = fmt.Sprintf("%q (%s)", name, id)
	}
	verb := "Started "
	if existing, _ := data["existing"].(bool); existing {
		verb = "Already started "
	}
	if attach == "" {
		return verb + label
	}
	return verb + label + " · " + attach
}

// sessionStatusSummary is session_status's result line: one line of
// status (running · 3 turns · $0.12), the entries read, or the count.
func sessionStatusSummary(data map[string]any) string {
	action, _ := data["action"].(string)
	if action == "" {
		n, _ := data["count"].(int)
		if n == 1 {
			return "1 session"
		}
		return fmt.Sprintf("%d sessions", n)
	}
	sess, _ := data["session"].(*SpawnedSession)
	if sess == nil {
		return ""
	}
	name := sess.Name
	if name == "" {
		name = sess.SessionID
	}
	switch action {
	case "stop":
		return fmt.Sprintf("%s %s", name, sess.Status)
	case "output":
		rows, _ := data["entries"].([]map[string]any)
		return fmt.Sprintf("%s · %s · %d %s", name, sess.Status, len(rows), pluralWord(len(rows), "entry", "entries"))
	}
	line := fmt.Sprintf("%s · %s · %d %s", name, sess.Status, sess.Turns, pluralWord(sess.Turns, "turn", "turns"))
	if sess.CostUSD > 0 {
		line += fmt.Sprintf(" · $%.2f", sess.CostUSD)
	}
	return line
}

// spawnPreview is the call row's argument: "name · project_dir" for
// spawn_session, "action name" for session_status.
func spawnPreview(tool string, args map[string]any) string {
	str := func(k string) string { v, _ := args[k].(string); return strings.TrimSpace(v) }
	switch tool {
	case "spawn_session":
		parts := []string{}
		if n := str("name"); n != "" {
			parts = append(parts, n)
		}
		if d := str("project_dir"); d != "" {
			parts = append(parts, d)
		}
		if len(parts) == 0 {
			p := []rune(str("prompt"))
			if len(p) > 60 {
				p = append(p[:60], '…')
			}
			return string(p)
		}
		return strings.Join(parts, " · ")
	case "session_status":
		action := str("action")
		if action == "" {
			action = "status"
		}
		if id := str("session_id"); id != "" {
			return action + " " + id
		}
		return action
	}
	return ""
}
