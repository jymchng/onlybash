package web

import (
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// What a browser gets is copied field by field: a new field of the daemon's
// stays here until somebody decides that it may go out. Tasks have settings,
// system prompts and folders in their metadata.

type session struct {
	ID         string             `json:"session_id"`
	Title      string             `json:"title,omitempty"`
	Branch     string             `json:"branch,omitempty"`
	Model      string             `json:"model,omitempty"`
	Status     core.SessionStatus `json:"status"`
	Background bool               `json:"background,omitempty"`
	Pinned     bool               `json:"pinned,omitempty"`
	Archived   bool               `json:"archived,omitempty"`
	CreatedAt  time.Time          `json:"created_at"`
	UpdatedAt  time.Time          `json:"updated_at"`
	// Of one session only.
	PermissionMode core.PermissionMode `json:"permission_mode,omitempty"`
	CannotSend     string              `json:"cannot_send,omitempty"`
}

func viewSession(s *core.Session) session {
	return session{ID: s.ID, Title: s.Title, Branch: s.Branch, Model: s.Model, Status: s.Status, Background: s.Background,
		Pinned: s.Pinned, Archived: s.Archived, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
}

type task struct {
	ID         string             `json:"task_id"`
	SessionID  string             `json:"session_id,omitempty"`
	ParentID   string             `json:"parent_task_id,omitempty"`
	State      core.TaskState     `json:"state"`
	Input      string             `json:"input"`
	Result     string             `json:"result,omitempty"`
	Error      string             `json:"error,omitempty"`
	Metadata   map[string]string  `json:"metadata,omitempty"`
	CreatedAt  time.Time          `json:"created_at"`
	StartedAt  *time.Time         `json:"started_at,omitempty"`
	FinishedAt *time.Time         `json:"finished_at,omitempty"`
	Spent      *core.TaskSpending `json:"spent,omitempty"`
	// Aside: a side question in a copy that is deleted, and no conversation.
	Aside bool `json:"aside,omitempty"`
}

func viewTask(t *core.Task) task {
	v := task{ID: t.ID, SessionID: t.SessionID, ParentID: t.ParentTaskID, State: t.State, Input: t.Input, Result: t.Result, Error: t.Error,
		CreatedAt: t.CreatedAt, StartedAt: t.StartedAt, FinishedAt: t.FinishedAt, Spent: t.Spent,
		Aside: t.Metadata["no_session_persistence"] == "true" && t.Metadata["tools"] == "none"}
	if dir := t.Metadata["project_dir"]; dir != "" {
		v.Metadata = map[string]string{"project_dir": dir}
	}
	return v
}

// stored is what is read of a transcript's entry.
type stored struct {
	Role       string `json:"role"`
	Content    string `json:"content"`
	ToolCalls  []call `json:"tool_calls"`
	ToolCallID string `json:"tool_call_id"`
	Name       string `json:"name"`

	Timestamp    time.Time   `json:"timestamp"`
	Model        string      `json:"model"`
	TaskID       string      `json:"task_id"`
	Notice       string      `json:"notice"`
	Stopped      bool        `json:"stopped"`
	Shown        *core.Shown `json:"shown"`
	MentionBytes *int        `json:"mention_bytes"`
	CommandBytes *int        `json:"command_bytes"`
}

type call struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type entry struct {
	Role       string        `json:"role"`
	Content    string        `json:"content,omitempty"`
	Files      []string      `json:"files,omitempty"`
	Notices    []core.Notice `json:"notices,omitempty"`
	ToolCalls  []call        `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	Name       string        `json:"name,omitempty"`
	Timestamp  time.Time     `json:"timestamp"`
	Model      string        `json:"model,omitempty"`
	TaskID     string        `json:"task_id,omitempty"`
	Notice     string        `json:"notice,omitempty"`
	Stopped    bool          `json:"stopped,omitempty"`
}

// viewEntry is e as the terminal shows it: of a prompt only what the person
// typed, not what the run added for the model.
func viewEntry(e *stored) entry {
	v := entry{Role: e.Role, Content: e.Content, ToolCalls: e.ToolCalls, ToolCallID: e.ToolCallID, Name: e.Name, Timestamp: e.Timestamp,
		Model: e.Model, TaskID: e.TaskID, Notice: e.Notice, Stopped: e.Stopped}
	switch e.Role {
	case "assistant", "tool":
	case "user":
		shown := skills.ShownOf(e.Content, e.Shown, e.MentionBytes, e.CommandBytes)
		v.Content, v.Files, v.Notices = shown.Text, shown.Files, shown.Notices
		if e.Shown == nil && runtime.AddedForModel(v.Content) {
			v.Content = "" // of a version that wrote nothing down about it
		}
	default:
		v.Content = ""
	}
	return v
}
