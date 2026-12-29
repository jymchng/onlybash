package server

import (
	"context"
	"slices"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// maxConversationDepth bounds the walk from a subagent's session up to the
// conversation that spawned it.
const maxConversationDepth = 16

// conversationID is the session id of the main conversation sessionID
// belongs to: a subagent's or teammate's session resolves to the session of
// the task that spawned it, walking up to a session nobody spawned. task is
// the task being run in sessionID (nil for a session-level call such as
// compaction). Model requests send this id, so everything under one
// conversation shares it, also a turn sent to a teammate from the agents hub.
//
//go:noinline
func conversationID(ctx context.Context, st store.Store, sessionID string, task *core.Task) string {
	id, _ := conversationPath(ctx, st, sessionID, task)
	return id
}

// conversationPath is conversationID with the subagents' sessions on the way,
// sessionID first.
func conversationPath(ctx context.Context, st store.Store, sessionID string, task *core.Task) (id string, below []string) {
	for range maxConversationDepth {
		if sessionID == "" || slices.Contains(below, sessionID) {
			return sessionID, below
		}
		parentID := ""
		if task != nil && task.SessionID == sessionID {
			parentID = task.ParentTaskID
		}
		if parentID == "" {
			parentID = spawnedBy(ctx, st, sessionID)
		}
		if parentID == "" {
			return sessionID, below
		}
		parent, err := st.GetTask(ctx, parentID)
		if err != nil || parent.SessionID == "" {
			return sessionID, below
		}
		below = append(below, sessionID)
		task, sessionID = parent, parent.SessionID
	}
	return sessionID, below
}

// spawnedBy is the parent task of the subagent task that started
// sessionID, or "" for a session nobody spawned.
func spawnedBy(ctx context.Context, st store.Store, sessionID string) string {
	tasks, err := st.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, NoTexts: true})
	if err != nil {
		return ""
	}
	var first *core.Task
	for _, t := range tasks {
		if t.ParentTaskID != "" && (first == nil || t.CreatedAt.Before(first.CreatedAt)) {
			first = t
		}
	}
	if first == nil {
		return ""
	}
	return first.ParentTaskID
}
