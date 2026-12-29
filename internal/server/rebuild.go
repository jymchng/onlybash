package server

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/store"
)

// openState opens the daemon's list of conversations. A damaged one is rebuilt
// (card #493): nobody loses anything by that, as the damaged file stays and nothing
// in the new list works by itself until the person says so.
func (s *Server) openState(ctx context.Context, path string) (*store.Memory, error) {
	sessions := filepath.Join(s.Config.DataDir, "sessions")
	mem, err := store.OpenMemoryFileWithSessionLogs(path, sessions, store.DefaultDeltaBytes)
	if !errors.Is(err, store.ErrDamaged) || mem != nil {
		return mem, err
	}
	damage := err
	mem, out, err := store.RebuildMemoryFile(path, sessions, store.DefaultDeltaBytes)
	if mem == nil {
		return nil, errs.Errorf("%w (it was not rebuilt: %w)", damage, err)
	}
	if err != nil {
		s.Logger.Warn("session state", "err", err)
	}
	s.finishDeletions(ctx, mem)
	f := folders{s: s, mem: mem, root: sessions, out: out, agents: map[string]string{}}
	if err := f.add(ctx); err != nil {
		return nil, errs.Errorf("%w (it was not rebuilt: %w)", damage, err)
	}
	if err := mem.Save(); err != nil {
		return nil, errs.Errorf("%w (the rebuilt one cannot be saved: %w)", damage, err)
	}
	s.Logger.Warn("the list of conversations was damaged and rebuilt", "damage", damage, "kept as", out.Kept,
		"conversations", out.Conversations, "from their folders", out.Folders, "schedules paused", out.Schedules)
	out.Write(filepath.Dir(path))
	return mem, nil
}

// folders adds the conversations, and turns, that only their folders tell of.
type folders struct {
	s      *Server
	mem    *store.Memory
	root   string
	out    *store.Rebuilt
	agents map[string]string // by provider and model
	kids   map[string]string // tasks of subagents, with the task that started each
}

func (f *folders) add(ctx context.Context) error {
	entries, err := os.ReadDir(f.root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f.kids = map[string]string{}
	logs := map[string][]*core.Event{}
	for _, e := range entries {
		id := e.Name()
		if !e.IsDir() || strings.HasPrefix(id, "_") || strings.HasPrefix(id, ".") {
			continue
		}
		events, _, err := f.mem.SessionEvents(ctx, id)
		if err != nil {
			f.s.Logger.Warn("rebuild: the events of a conversation cannot be read", "session_id", id, "err", err)
		}
		logs[id] = events
		for _, ev := range events {
			if kid, _ := ev.Data["child_task_id"].(string); kid != "" && ev.Type == "subagent.started" {
				f.kids[kid] = ev.TaskID
			}
		}
	}
	for id, events := range logs {
		if err := f.conversation(ctx, id, events); err != nil {
			return err
		}
	}
	return f.count(ctx)
}

// conversation adds what the list does not have of one folder.
func (f *folders) conversation(ctx context.Context, id string, events []*core.Event) error {
	tasks, err := f.mem.ListTasks(ctx, store.TaskFilter{SessionID: id})
	if err != nil {
		return err
	}
	sess, err := f.mem.GetSession(ctx, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	entries := readEntries(filepath.Join(f.root, id, "memory", "transcript.json"))
	found := f.turns(id, events, entries)
	for _, t := range tasks {
		delete(found.tasks, t.ID)
	}
	if sess != nil && len(found.tasks) == 0 || sess == nil && len(found.tasks)+len(tasks) == 0 {
		return nil // all is known, or there never was a turn
	}
	dir := found.dir
	if dir == "" {
		dir = snapshotProject(filepath.Join(f.root, id, "snapshots.json"))
	}
	for _, t := range tasks {
		dir = cmp.Or(dir, t.Metadata[ProjectDirKey])
	}
	agent := ""
	if sess != nil {
		agent = sess.AgentID
	} else if agent, err = f.agent(ctx, found.provider, found.model); err != nil {
		return err
	}
	var first, last time.Time
	for _, t := range found.tasks {
		if t.AgentID = agent; t.Metadata[ProjectDirKey] == "" && dir != "" {
			t.Metadata[ProjectDirKey] = dir
		}
		if err := f.mem.CreateTask(ctx, t); err != nil && !errors.Is(err, store.ErrConflict) {
			return err
		}
		if first.IsZero() || t.CreatedAt.Before(first) {
			first = t.CreatedAt
		}
		if t.FinishedAt.After(last) {
			last = *t.FinishedAt
		}
	}
	if sess != nil {
		return nil
	}
	if first.IsZero() {
		first, last = tasks[0].CreatedAt, tasks[len(tasks)-1].CreatedAt
	}
	sess = &core.Session{
		ID: id, AgentID: agent, MachineID: f.s.Config.MachineID, Runtime: core.RuntimeFreehand,
		Model: found.model, Provider: found.provider, Status: core.SessionStopped, Title: found.title,
		Endpoint: core.Endpoint{Transport: f.s.Config.Transport, Subject: core.SubjectFor(id)},
		Version:  1, CreatedAt: first, UpdatedAt: last, HeartbeatAt: last, LeaseExpiry: last,
	}
	store.CarefulMode(sess)
	if slices.ContainsFunc(slices.Collect(maps.Values(found.tasks)), func(t *core.Task) bool { return t.ParentTaskID == "" }) {
		f.out.Folders++
	}
	return f.mem.CreateSession(ctx, sess)
}

// foundTurns is what the files of one conversation say about it.
type foundTurns struct {
	tasks                       map[string]*core.Task
	dir, provider, model, title string
}

// turns finds the turns of a conversation in its events and in its text.
func (f *folders) turns(session string, events []*core.Event, entries []runtime.TranscriptEntry) foundTurns {
	out := foundTurns{tasks: map[string]*core.Task{}}
	at := func(id string, when time.Time) *core.Task {
		t := out.tasks[id]
		if t == nil {
			end := when
			t = &core.Task{
				ID: id, SessionID: session, ParentTaskID: f.kids[id], State: core.TaskCompleted, Execution: core.DefaultExecutionConfig(),
				Metadata: map[string]string{}, CreatedAt: when, StartedAt: &end, FinishedAt: &end, Version: 1,
			}
			out.tasks[id] = t
		}
		if when.Before(t.CreatedAt) {
			t.CreatedAt = when
		}
		if when.After(*t.FinishedAt) {
			*t.FinishedAt = when
		}
		return t
	}
	set := func(to *string, from map[string]any, name string) {
		if v, _ := from[name].(string); v != "" {
			*to = v
		}
	}
	for _, ev := range events {
		if ev.TaskID == "" {
			continue
		}
		t := at(ev.TaskID, ev.At)
		switch ev.Type {
		case "task.started":
			from, _ := ev.Data["from"].(map[string]any)
			set(&t.ParentTaskID, from, "parent_task_id")
			set(&out.dir, from, "project_dir")
			set(&out.provider, from, "provider")
			set(&out.model, from, "model")
			for _, key := range []string{ProjectDirKey, core.MetaWorkflowRunID, "no_session_persistence"} {
				if v, _ := from[key].(string); v != "" {
					t.Metadata[key] = v
				}
			}
		case "context.usage":
			set(&out.provider, ev.Data, "provider")
			set(&out.model, ev.Data, "model")
		case "session.titled":
			set(&out.title, ev.Data, "title")
		case "task.completed":
			t.State, t.Error = core.TaskCompleted, ""
			set(&t.Result, ev.Data, "output")
		case "task.failed":
			t.State = core.TaskFailed
			set(&t.Error, ev.Data, "error")
		case "task.cancelled":
			t.State, t.Error = core.TaskCancelled, "cancelled"
		}
	}
	turn := ""
	for i, en := range entries {
		if en.Role == model.RoleUser && en.TaskID != "" {
			turn = en.TaskID
			shown := skills.ShownOf(en.Content, en.Shown, en.MentionBytes, en.CommandBytes)
			if t := at(turn, en.Timestamp); t.Input == "" {
				t.Input = shown.Label()
			}
		}
		if turn == "" {
			continue // of a version that did not name the turn
		}
		if en.Role == model.RoleAssistant {
			t := at(turn, en.Timestamp)
			if len(en.ToolCalls) == 0 && (i+1 == len(entries) || entries[i+1].Role == model.RoleUser) && t.Result == "" && t.State == core.TaskCompleted {
				t.Result = en.Content
			}
			out.model = cmp.Or(en.Model, out.model)
		}
	}
	if len(out.tasks) == 0 && len(entries) > 0 {
		t := at(core.NewID(core.PrefixTask), entries[0].Timestamp)
		at(t.ID, entries[len(entries)-1].Timestamp)
		for _, en := range entries {
			if shown := skills.ShownOf(en.Content, en.Shown, en.MentionBytes, en.CommandBytes); en.Role == model.RoleUser && t.Input == "" {
				t.Input = shown.Label()
			}
		}
	}
	return out
}

// agent is the one for a provider and model that a client would use as well.
func (f *folders) agent(ctx context.Context, provider, modelName string) (string, error) {
	provider, modelName = cmp.Or(provider, f.s.Config.Provider), cmp.Or(modelName, f.s.Config.Model)
	key := provider + "\n" + modelName
	if id := f.agents[key]; id != "" {
		return id, nil
	}
	labels := map[string]string{"auto": "true", "auto_kind": "cli"}
	have, err := f.mem.ListAgents(ctx, store.AgentFilter{Label: labels})
	if err != nil {
		return "", err
	}
	for _, a := range have {
		if a.Provider == provider && a.Model == modelName {
			f.agents[key] = a.ID
			return a.ID, nil
		}
	}
	now := core.Now()
	a := &core.Agent{ID: core.NewID(core.PrefixAgent), Name: "onlybash-cli", Provider: provider, Model: modelName, Runtime: core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(), Labels: labels, Version: 1, CreatedAt: now, UpdatedAt: now}
	f.agents[key] = a.ID
	return a.ID, f.mem.CreateAgent(ctx, a)
}

// count says how many conversations a person finds in the list now.
func (f *folders) count(ctx context.Context) error {
	rows, err := f.mem.ListTasks(ctx, store.TaskFilter{Resumable: true, LatestPerSession: true})
	if err != nil {
		return err
	}
	f.out.Conversations = len(rows)
	for _, t := range rows {
		if t.Metadata[ProjectDirKey] == "" {
			f.out.Nowhere++
		}
	}
	return nil
}

// readEntries reads a conversation's text, as far as it can be read. It changes
// nothing: the conversation is mended when somebody opens it.
func readEntries(path string) []runtime.TranscriptEntry {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return disk.Salvage[runtime.TranscriptEntry](b, "entries")
}

// snapshotProject is the project of the newest file snapshot of a conversation.
func snapshotProject(path string) string {
	b, _ := os.ReadFile(path)
	records := disk.Salvage[struct{ Project string }](b, "records")
	for _, r := range slices.Backward(records) {
		if r.Project != "" {
			return r.Project
		}
	}
	return ""
}
