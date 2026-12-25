package client

import (
	"context"
	"errors"
	"net/url"

	"github.com/jymchng/onlybash/internal/snapshot"
)

// RewindPrompt is one prompt of GET /v1/sessions/{id}/rewind (PRD-059).
type RewindPrompt struct {
	_               [0]func()
	N               int    `json:"n"`
	TaskID          string `json:"task_id"`
	Text            string `json:"text"`
	Files           int    `json:"files"`
	Insertions      int    `json:"insertions"`
	Deletions       int    `json:"deletions"`
	CanRestoreFiles bool   `json:"can_restore_files"`
	Reason          string `json:"reason"`
}

// RewindInfo is what a session can be rewound to.
type RewindInfo struct {
	Prompts  []RewindPrompt `json:"prompts"`
	CanUndo  bool           `json:"can_undo"`
	FilesOff string         `json:"files_off"`
	// Summaries: SummarizePart works. UndoSummary: undo is of a summary.
	Summaries   bool `json:"summaries"`
	UndoSummary bool `json:"undo_summary"`
}

// RewindRequest is POST /v1/sessions/{id}/rewind.
type RewindRequest struct {
	_            [0]func()
	TaskID       string `json:"task_id,omitempty"`
	Scope        string `json:"scope,omitempty"` // conversation, files or both; summary with Undo
	DryRun       bool   `json:"dry_run,omitempty"`
	OnConflict   string `json:"on_conflict,omitempty"` // refuse (default), skip or force
	ExpectedTree string `json:"expected_tree,omitempty"`
	Undo         bool   `json:"undo,omitempty"`
}

// RewindResult is what a rewind did, or for a dry run would do.
type RewindResult struct {
	Scope             string           `json:"scope"`
	Files             *snapshot.Result `json:"files"`
	Conversation      string           `json:"conversation"` // unchanged, cut, new_session or restored
	ConversationError string           `json:"conversation_error"`
}

// RewindInfo lists the prompts of a session and what their turns changed.
func (c *Client) RewindInfo(ctx context.Context, id string) (*RewindInfo, error) {
	var out RewindInfo
	if err := c.do(ctx, "GET", "/v1/sessions/"+id+"/rewind", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SessionDiff is what a session, or one of its turns, changed: a git patch.
type SessionDiff struct {
	Patch  string `json:"patch"`
	Cut    bool   `json:"cut"`    // its last files are missing
	Reason string `json:"reason"` // why there is none
}

// SessionDiff reads what a session changed, or with a task one turn.
func (c *Client) SessionDiff(ctx context.Context, id, task string) (*SessionDiff, error) {
	var out SessionDiff
	if err := c.do(ctx, "GET", "/v1/sessions/"+id+"/diff?task_id="+url.QueryEscape(task), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Rewind restores files, cuts the conversation, or both.
func (c *Client) Rewind(ctx context.Context, id string, req RewindRequest) (*RewindResult, error) {
	var out RewindResult
	if err := c.do(ctx, "POST", "/v1/sessions/"+id+"/rewind", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SummarizePart summarizes the messages "from" prompt n of RewindInfo on, or
// "up_to" it, and leaves the others.
func (c *Client) SummarizePart(ctx context.Context, id, part string, n int, task, instructions string) (*CompactResult, error) {
	var out CompactResult
	body := map[string]any{"part": part, "prompt": n, "task_id": task, "instructions": instructions}
	if err := c.do(ctx, "POST", "/v1/sessions/"+id+"/compact", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// IsRewindConflict reports a rewind refused because files changed.
func IsRewindConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == "rewind_conflict"
}
