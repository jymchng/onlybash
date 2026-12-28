package server

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// stopWait is how long the tool waits for a subagent to have ended, so that
// the notice of its end reaches the turn that stopped it.
const stopWait = 5 * time.Second

// stopAgent is kill_shell for a subagent: it stops one that this run's
// conversation started, with what that one started, and refuses every other.
// ref is its task, session or agent id, its name or its description.
func (m *messenger) stopAgent(ctx context.Context, ref string) (string, error) {
	tree, err := api.SessionTaskTree(ctx, m.exec.srv.Store, m.session.ID)
	if err != nil {
		return "", err
	}
	mine, persons := map[string]bool{}, map[string]bool{}
	for _, t := range tree {
		if t.SessionID == m.session.ID {
			mine[t.ID] = true
		}
		if t.Metadata[forkKey] != "" && t.SessionID != "" {
			persons[t.SessionID] = true // the person's /subtask, with its later turns
		}
	}
	var hits, all []*core.Task
	var names []string
	for _, t := range tree {
		if !mine[t.ParentTaskID] || t.Metadata[forkKey] != "" || persons[t.SessionID] || !m.exec.active(t.ID) {
			continue
		}
		if s := t.Metadata[scriptKey]; s != "" && s != m.task.Metadata[scriptKey] {
			continue // the workflow started it; stopping that ends it
		}
		called := []string{t.ID, t.SessionID, t.AgentID, t.Metadata[teammateKey], t.Metadata["description"]}
		if ag, err := m.exec.srv.Store.GetAgent(ctx, t.AgentID); err == nil {
			called = append(called, ag.Name)
		}
		name := cmp.Or(called[3], called[4], called[len(called)-1])
		all, names = append(all, t), append(names, fmt.Sprintf("%s (%s)", t.ID, name))
		if ref != "" && slices.ContainsFunc(called, func(s string) bool { return strings.EqualFold(s, ref) }) {
			hits = append(hits, t)
		}
	}
	switch {
	case len(all) == 0:
		return "", errs.Errorf("no subagent that you started is running")
	case len(hits) == 0:
		return "", errs.Errorf("it is no running subagent that you started. Those are: %s", strings.Join(names, ", "))
	case len(hits) > 1:
		return "", errs.Errorf("several of your subagents are called that. Name one by its id: %s", strings.Join(names, ", "))
	}
	t := hits[0]
	m.exec.Cancel(t.ID)
	if t.SessionID != "" {
		m.exec.stopTree(ctx, t.SessionID)
	}
	for end := time.Now().Add(stopWait); m.exec.active(t.ID) && time.Now().Before(end) && ctx.Err() == nil; {
		time.Sleep(20 * time.Millisecond)
	}
	return names[slices.Index(all, t)], nil
}

// stopTree stops every task of a session and of the subagents it started, and
// their commands in the background, and returns how many commands those were.
func (e *Executor) stopTree(ctx context.Context, session string) (commands int) {
	tasks, err := api.SessionTaskTree(ctx, e.srv.Store, session)
	if err != nil {
		slog.Warn("stop a subagent", "session_id", session, "err", err)
	}
	for _, t := range tasks {
		if !t.State.Terminal() {
			e.Cancel(t.ID)
		}
		for _, sh := range e.srv.shells.List(cmp.Or(t.SessionID, session)) {
			if sh.State == runtime.ShellRunning {
				if _, was := e.srv.shells.Kill(sh.ID); was {
					commands++
				}
			}
		}
	}
	return commands
}

// stopWaiting stops what this run's conversation still has at work: its
// subagents, with all that they started, and its workflows.
func (m *messenger) stopWaiting(ctx context.Context) (names []string) {
	tree, err := api.SessionTaskTree(ctx, m.exec.srv.Store, m.session.ID)
	if err != nil {
		slog.Warn("stop background work", "session_id", m.session.ID, "err", err)
	}
	for _, sh := range m.exec.srv.shells.List(m.session.ID) {
		if sh.Workflow == nil || sh.State != runtime.ShellRunning {
			continue
		}
		if _, was := m.exec.srv.shells.Kill(sh.ID); was {
			names = append(names, sh.Workflow.Name)
		}
	}
	mine := map[string]bool{}
	for _, t := range tree {
		mine[t.ID] = t.SessionID == m.session.ID
	}
	var stopped []string
	for _, t := range tree {
		if !mine[t.ParentTaskID] || t.ID == m.task.ID || !m.exec.active(t.ID) {
			continue
		}
		if t.Metadata[scriptKey] == "" { // else the workflow has the name
			name := cmp.Or(t.Metadata[teammateKey], t.Metadata["description"])
			if ag, err := m.exec.srv.Store.GetAgent(ctx, t.AgentID); name == "" && err == nil {
				name = ag.Name
			}
			names = append(names, cmp.Or(name, t.ID))
		}
		stopped = append(stopped, t.ID)
		m.exec.Cancel(t.ID)
		if t.SessionID != "" {
			m.exec.stopTree(ctx, t.SessionID)
		}
	}
	for end := time.Now().Add(stopWait); slices.ContainsFunc(stopped, m.exec.active) && time.Now().Before(end) && ctx.Err() == nil; {
		time.Sleep(20 * time.Millisecond)
	}
	return names
}
