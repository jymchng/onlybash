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

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// SpawnRequest is one spawn_session call.
type SpawnRequest struct {
	_              [0]func()
	Prompt         string `json:"prompt"`
	Name           string `json:"name,omitempty"`
	ProjectDir     string `json:"project_dir,omitempty"`
	Model          string `json:"model,omitempty"`
	Effort         string `json:"effort,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	Isolation      string `json:"isolation,omitempty"`
	Host           string `json:"host,omitempty"`
	// Workspace says where a session on another host works (PRD-012).
	Workspace *SpawnWorkspace `json:"workspace,omitempty"`
	// Notify asks for a notice when one of the session's turns ends
	// (default true; the tool decodes a missing field as true).
	Notify     bool   `json:"notify"`
	ToolCallID string `json:"-"`
	// Wanted is the looser permission mode that the call named, set by Settle
	// when the session gets a narrower one.
	Wanted core.PermissionMode `json:"-"`
}

// SpawnWorkspace is the folder of a session on another host: an existing
// folder there, a fresh clone of a git URL, or this project's HEAD sent as
// a git bundle (from_local).
type SpawnWorkspace struct {
	Dir string        `json:"dir,omitempty"`
	Git *SpawnGitRepo `json:"git,omitempty"`
}

// SpawnGitRepo is a workspace cloned on the remote host.
type SpawnGitRepo struct {
	URL                string `json:"url,omitempty"`
	Ref                string `json:"ref,omitempty"`
	FromLocal          bool   `json:"from_local,omitempty"`
	IncludeUncommitted bool   `json:"include_uncommitted,omitempty"`
	// BundleID is set by the daemon after uploading a from_local bundle.
	BundleID string `json:"bundle_id,omitempty"`
}

// HostInfo is what a run may know about a remote host: its name,
// description and status, never its URL or token.
type HostInfo struct {
	_           [0]func()
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status,omitempty"`
	Reason      string `json:"reason,omitempty"`
	AllowSpawn  bool   `json:"allow_spawn"`
}

// SpawnResult is what spawn_session returns.
type SpawnResult struct {
	_          [0]func()
	SessionID  string `json:"session_id"`
	TaskID     string `json:"task_id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	ProjectDir string `json:"project_dir"`
	Status     string `json:"status"` // "started"
	Worktree   string `json:"worktree,omitempty"`
	// Mode is the permission mode it starts in, "" when the other host decides.
	Mode core.PermissionMode `json:"permission_mode,omitempty"`
	// Existing is true when a retried tool call found the session its
	// first attempt started.
	Existing bool `json:"existing,omitempty"`
}

// SpawnedSession is a spawned session's state as session_status reports it.
type SpawnedSession struct {
	_             [0]func()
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
	// Reason explains an unreachable host.
	Reason string `json:"reason,omitempty"`
	// StoppedCommands is how many background commands a stop ended.
	StoppedCommands int `json:"stopped_commands,omitempty"`
}

// SessionSpawner starts and controls sessions for spawn_session and
// session_status; the server provides it. Status, Output and Stop refuse
// sessions this run's conversation did not spawn.
type SessionSpawner interface {
	// Settle fills in the folder and the permission mode that the session will
	// have: never a looser one than the conversation has now.
	Settle(ctx context.Context, req *SpawnRequest) error
	Spawn(ctx context.Context, req SpawnRequest) (*SpawnResult, error)
	Status(ctx context.Context, session string) (*SpawnedSession, error)
	Output(ctx context.Context, session string, limit int) (map[string]any, error)
	Stop(ctx context.Context, session string) (*SpawnedSession, error)
	List(ctx context.Context) ([]SpawnedSession, error)
	// Hosts lists the remote hosts; check runs their handshakes.
	Hosts(ctx context.Context, check bool) []HostInfo
}

const (
	defaultOutputEntries = 20
	maxOutputEntries     = 200
)

const spawnSessionDescription = "Start a separate OnlyBash session that the user opens and continues on their own, and return at once. Not for a subagent, an agent or a helper, also not in the background: those are started with task.\n" +
	"- A session is independent: it keeps running after this turn, the user sees it in the agents hub and can attach to it (`onlybash attach <name>`), continue it and resume it. It does not see this conversation, so the prompt must stand on its own: say what to do, where, and what done looks like.\n" +
	"- When the user wants a subagent, an agent, a helper or a cheaper model for some work, use the task tool: it runs in the background too. Use spawn_session only when they ask for a session, or for work in another folder, on another host, or that has to outlive this conversation.\n" +
	"- When one of its turns ends you get a notice with its outcome (unless notify is false). Message it with send_message, read its state or recent output with session_status, stop it with session_status action=stop.\n" +
	"- The session works in project_dir (default: this project) under that folder's own settings and the permission mode you name (default: the project's default mode), but never in a looser mode than yours; it gets none of your permissions. The user may be asked before it starts."

const sessionStatusDescription = "Follow the sessions you started with spawn_session, without disturbing them.\n" +
	"- action=status (default): its state (running, idle, stopped, failed), turns, tokens and cost.\n" +
	"- action=output: its latest transcript entries (limit, default 20, at most 200).\n" +
	"- action=stop: cancel its running turn and its background commands; the conversation is kept and can be continued.\n" +
	"- action=list: every session this conversation started.\n" +
	"- action=hosts: the remote hosts spawn_session can use, with their status.\n" +
	"Only sessions started from this conversation can be read or stopped."

func (e *EngineImpl) spawnSessionTool(cfg *Config) tool {
	desc := spawnSessionDescription
	if hosts := cfg.Spawner.Hosts(context.Background(), false); len(hosts) > 0 {
		var names []string
		for _, h := range hosts {
			n := h.Name
			if h.Description != "" {
				n += " (" + h.Description + ")"
			}
			if !h.AllowSpawn {
				n += " [spawning not allowed]"
			}
			names = append(names, n)
		}
		desc += "\n- host starts the session on another OnlyBash server instead of this machine: " + strings.Join(names, ", ") +
			". It runs under that server's own model, keys and settings; workspace says which folder it works in there (an existing dir, a git url to clone, or git.from_local to send this project's HEAD). Its id is <host>:<id>, and send_message, session_status and its notices work as for local sessions."
	}
	return tool{
		schema: model.ToolSchema{
			Name:        "spawn_session",
			Description: desc,
			Parameters: objectSchema(map[string]any{
				"prompt":          stringSchema("The session's first message. It must stand on its own: the session does not see this conversation."),
				"name":            stringSchema("A short name for the session, shown in the agents hub and used by `onlybash attach <name>`."),
				"project_dir":     stringSchema("The folder the session works in: absolute, ~/…, or relative to this project. It must exist. Default: this project."),
				"model":           stringSchema("Model for the session (\"model\" or \"provider/model\"). Default: the daemon's default model."),
				"effort":          stringSchema("Reasoning effort for the session: low, medium, high, xhigh, max, or the word the user gave."),
				"permission_mode": enumSchema("The session's permission mode, at most as loose as yours. Default: the project's default mode, as for any new session.", "auto", "manual", "acceptEdits", "plan", "dontAsk", "bypassPermissions"),
				"isolation":       enumSchema("worktree: the session works in its own git worktree of project_dir. Default: none.", "none", "worktree"),
				"notify":          typeSchema("boolean", "Get a notice when one of the session's turns ends (default true)."),
				"host":            stringSchema("Start the session on this remote OnlyBash host (session_status action=hosts lists them). Default: this machine."),
				"workspace": map[string]any{
					"type":        "object",
					"description": "With host: the folder there. {\"dir\": \"/srv/work\"} (an existing folder; default: the host's defaultProjectDir), {\"git\": {\"url\": \"…\", \"ref\": \"main\"}} (a fresh clone), or {\"git\": {\"from_local\": true, \"include_uncommitted\": false}} (this project's HEAD, sent as a git bundle).",
					"properties": map[string]any{
						"dir": stringSchema("An existing folder on the host."),
						"git": map[string]any{"type": "object", "properties": map[string]any{
							"url":                 stringSchema("Repository to clone on the host."),
							"ref":                 stringSchema("Branch, tag or commit to check out."),
							"from_local":          typeSchema("boolean", "Send this project's HEAD to the host as a git bundle."),
							"include_uncommitted": typeSchema("boolean", "With from_local: include uncommitted changes."),
						}},
					},
				},
			}, "prompt"),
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
			req.Host = strings.TrimSpace(req.Host)
			if req.Host == "local" {
				req.Host = ""
			}
			if req.Workspace != nil && req.Workspace.Git != nil {
				req.Workspace.Git.BundleID = "" // set by the daemon only
			}
			if req.Workspace != nil && req.Host == "" {
				return errorResult("workspace is for a session on another host; use project_dir here")
			}
			req.ToolCallID = toolCallIDFrom(ctx)
			if err := cfg.Spawner.Settle(ctx, &req); err != nil {
				return errorResult("%v", err)
			}
			if r := e.permitSpawn(ctx, cfg, &req); r != nil {
				return *r
			}
			wanted := req.Wanted
			res, err := cfg.Spawner.Spawn(ctx, req)
			if err != nil {
				return errorResult("%v", err)
			}
			attach := res.Name
			if attach == "" {
				attach = res.SessionID
			}
			host := res.Host
			if host == "" {
				host = "local"
			}
			if host != "local" && res.Name != "" {
				attach = host + ":" + res.Name
			}
			data := map[string]any{
				"session_id":  res.SessionID,
				"task_id":     res.TaskID,
				"name":        res.Name,
				"host":        host,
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
			if res.Mode != "" {
				data["permission_mode"] = string(res.Mode)
			}
			if wanted != "" && res.Mode != "" {
				data["message"] = narrowerMode(wanted, res.Mode)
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
			Parameters: objectSchema(map[string]any{
				"session_id": stringSchema("The session's id or name, as spawn_session returned it. Not needed for action=list."),
				"action":     enumSchema("What to do (default status).", "status", "output", "stop", "list", "hosts"),
				"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": maxOutputEntries, "description": "action=output: how many of the latest entries (default 20)."},
			}),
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
			if action != "list" && action != "hosts" && session == "" {
				return errorResult("session_id is required for action=%s; call with action=list to see your sessions", action)
			}
			switch action {
			case "hosts":
				hosts := cfg.Spawner.Hosts(ctx, true)
				if hosts == nil {
					hosts = []HostInfo{}
				}
				return toolResult{Data: map[string]any{"action": "hosts", "hosts": hosts, "count": len(hosts)}}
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
	if host, _ := data["host"].(string); host != "" && host != "local" {
		label += " on " + host
	}
	verb := "Started "
	if existing, _ := data["existing"].(bool); existing {
		verb = "Already started "
	}
	if note, _ := data["message"].(string); note != "" {
		label += " · " + note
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
	if action == "hosts" {
		n, _ := data["count"].(int)
		return fmt.Sprintf("%d %s", n, pluralWord(n, "host", "hosts"))
	}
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
			parts = append(parts, string(p))
		}
		if h := str("host"); h != "" && h != "local" {
			parts = append(parts, "@"+h)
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
