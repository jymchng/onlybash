package server

// spawner implements spawn_session and session_status for one run (PRDs
// 009 and 010). A spawned session is created the way `onlybash --bg` creates
// one: its own agent (no settings, permissions or budget copied from the
// spawner), a background project session, and a first task with the
// project_dir and interactive metadata. Lineage is recorded on the session
// (core.Session.SpawnedBy) and in the task metadata, never as a
// parent_task_id, so the spawned session stays its own conversation: its
// model requests carry its own session id.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Task metadata recording who spawned a session's first task.
const (
	SpawnedBySessionKey  = core.MetaSpawnedBy
	SpawnedByTaskKey     = "spawned_by_task"
	SpawnedByToolCallKey = "spawned_by_tool_call"
)

const (
	// spawnClaimTTL keeps a spawn's idempotency claim long enough for any
	// retry of the same tool call.
	spawnClaimTTL = 24 * time.Hour
	// noticeAnswerMax caps the answer a completion notice carries.
	noticeAnswerMax = 8 << 10
	// outputEntryMax caps one transcript entry in session_status output.
	outputEntryMax = 2000
)

type spawner struct {
	exec    *Executor
	task    *core.Task
	session *core.Session
}

var _ runtime.SessionSpawner = (*spawner)(nil)

// spawnEnabled reports whether runs get spawn_session: settings
// spawnSessions (default on), and only on a daemon that works in the
// user's project folders (a shared server never opens paths a caller names).
func (s *Server) spawnEnabled(on config.Switches) bool {
	return s.ext != nil && s.ext.localProjects && on.SpawnSessions
}

func (sp *spawner) Spawn(ctx context.Context, req runtime.SpawnRequest) (*runtime.SpawnResult, error) {
	// Once more: the person may have changed the mode while they were asked.
	if err := sp.Settle(ctx, &req); err != nil {
		return nil, err
	}
	if h := strings.TrimSpace(req.Host); h != "" && h != "local" {
		start := sp.spawnRemote
		if sp.exec.srv.fabricMachine(ctx, h) {
			start = sp.spawnFabric
		}
		res, err := start(ctx, req)
		if res != nil {
			res.Mode = core.PermissionMode(req.PermissionMode)
		}
		return res, err
	}
	key := ""
	if req.ToolCallID != "" {
		key = "spawn:" + sp.session.ID + ":" + req.ToolCallID
	}
	res, err := sp.spawnHere(ctx, req, spawnHow{
		claimKey: key,
		find:     func() *runtime.SpawnResult { return sp.findSpawned(ctx, req.ToolCallID) },
		origin:   core.SpawnOrigin{SessionID: sp.session.ID, TaskID: sp.task.ID, ToolCallID: req.ToolCallID, Notify: req.Notify},
		dir:      req.ProjectDir,
	})
	if err != nil || res.Existing {
		return res, err
	}
	sp.exec.recordEvent(ctx, sp.task, sp.session, core.Event{Type: "session.spawned", Data: map[string]any{
		"session_id": res.SessionID, "task_id": res.TaskID, "name": res.Name, "host": res.Host,
		"project_dir": res.ProjectDir, "tool_call_id": req.ToolCallID,
	}})
	return res, nil
}

// spawnHow says who asks for a session here and how a retry is found.
type spawnHow struct {
	claimKey string
	find     func() *runtime.SpawnResult
	origin   core.SpawnOrigin
	// dir is the folder when the caller resolved it (a remote host's
	// workspace); else the request's project_dir is resolved.
	dir string
	// meta is added to the first task's metadata (a fabric request's
	// reply address, PRD-014).
	meta map[string]string
	// taskID and sessionID name what is made ("" makes new ids); a schedule
	// chose them before the start (PRD-063).
	taskID, sessionID string
	// edit adjusts the first task before it is stored.
	edit func(*core.Task)
}

// spawnHere starts a background session in this daemon: for a run of its
// own (spawn_session) or for another host (POST /v1/remote/spawn).
func (sp *spawner) spawnHere(ctx context.Context, req runtime.SpawnRequest, how spawnHow) (*runtime.SpawnResult, error) {
	st := sp.exec.srv.Store
	if how.claimKey != "" {
		fresh, err := st.ClaimIdempotency(ctx, how.claimKey, spawnClaimTTL)
		if err != nil {
			return nil, errs.Errorf("claim spawn: %w", err)
		}
		if !fresh {
			if prev := how.find(); prev != nil {
				return prev, nil
			}
			return nil, errors.New("this tool call is already starting a session; call session_status action=list to find it")
		}
	}
	dir := how.dir
	if dir == "" {
		var err error
		if dir, err = sp.resolveDir(req.ProjectDir); err != nil {
			return nil, err
		}
	}
	var mode core.PermissionMode
	if req.PermissionMode != "" {
		m, ok := core.ParsePermissionMode(req.PermissionMode)
		if !ok {
			return nil, errs.Errorf("permission_mode %q: use auto, manual, acceptEdits, plan, dontAsk or bypassPermissions", req.PermissionMode)
		}
		mode = m
	}
	effort, _ := model.ReadEffort(req.Effort)
	if effort == "" && strings.TrimSpace(req.Effort) != "" {
		return nil, errs.Errorf("effort %q: %s", req.Effort, model.EffortProblem(req.Effort))
	}
	isolation := strings.ToLower(strings.TrimSpace(req.Isolation))
	if isolation != "" && isolation != "none" && isolation != "worktree" {
		return nil, errs.Errorf("isolation %q: use none or worktree", req.Isolation)
	}

	taskID := firstNonEmpty(how.taskID, core.NewID(core.PrefixTask))
	meta := map[string]string{ProjectDirKey: dir, InteractiveKey: "true", runtime.UnattendedKey: "true"}
	if how.origin != (core.SpawnOrigin{}) {
		meta[SpawnedBySessionKey] = how.origin.SessionID
		meta[SpawnedByTaskKey] = how.origin.TaskID
		meta[SpawnedByToolCallKey] = how.origin.ToolCallID
	}
	if how.origin.Host != "" {
		meta[core.MetaSpawnedByHost] = how.origin.Host
	}
	if effort != "" {
		meta["effort"] = effort
	}
	if sp.task != nil && dir == sp.task.Metadata[ProjectDirKey] && sp.task.Metadata[SettingsDirKey] != "" {
		meta[SettingsDirKey] = sp.task.Metadata[SettingsDirKey] // same folder, same settings
	}
	if sp.task != nil && sp.task.Metadata[flagKey] != "" {
		meta[flagKey] = sp.task.Metadata[flagKey] // what the person typed holds here too
	}
	if sp.task != nil {
		if d := strings.Join(sandboxedDirs(sandboxDirs(sp.task)), "\n"); d != "" {
			meta[sandboxDirsKey] = d // another folder is no way out of the sandbox
		}
	}
	if sp.task != nil {
		// Its flags only take away; a session is no way around them. It is not
		// the agent of a file, though.
		inheritRestrictions(meta, sp.task)
		delete(meta, agentDefinitionKey)
	}
	if sp.task != nil && sp.session.ID != "" { // the run's own conversation, not another computer's
		meta[core.MetaSpeaksAtMost] = string((&messenger{exec: sp.exec, task: sp.task, session: sp.session}).modeNow(ctx))
	}
	for k, v := range how.meta {
		meta[k] = v
	}
	workspace := dir
	sessID := firstNonEmpty(how.sessionID, core.NewID(core.PrefixSession))
	var wtPath string
	if isolation == "worktree" {
		id := strings.ToLower(taskID)
		of := &core.Task{ID: taskID, SessionID: sessID, Metadata: meta}
		in := &core.Session{ID: sessID, Title: strings.TrimSpace(req.Name), Model: req.Model}
		w, werr := sp.exec.makeWorktree(ctx, of, in, dir, "session-"+id[len(id)-8:], ownBranch("session-"+id[len(id)-8:]), func(_ string, data map[string]any) {
			if msg, _ := data["message"].(string); msg != "" { // no turn to tell it in yet
				slog.Warn(msg, "event", data["event"], "session_id", sessID)
			}
		})
		if werr != nil {
			return nil, errs.Errorf("isolation worktree: %w", werr)
		}
		meta[ProjectDirKey] = w.Dir
		if meta[SettingsDirKey] == "" {
			meta[SettingsDirKey] = dir
		}
		meta["worktree"] = w.Path
		meta["worktree_branch"] = w.Branch
		workspace, wtPath = w.Dir, w.Path
	}

	name := strings.TrimSpace(req.Name)
	var origin *core.SpawnOrigin
	if how.origin != (core.SpawnOrigin{}) {
		o := how.origin
		o.At = core.Now()
		origin = &o
	}
	agent, sess, err := sp.madeBefore(ctx, how.sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		if agent, err = sp.newAgent(ctx, req.Model, sessID); err != nil {
			return nil, err
		}
		if sess, err = sp.newSession(ctx, agent, workspace, name, origin, sessID); err != nil {
			return nil, err
		}
	}
	exec := agent.Execution
	exec.PermissionMode = mode
	t := &core.Task{
		ID:        taskID,
		AgentID:   agent.ID,
		SessionID: sess.ID,
		State:     core.TaskCreated,
		Input:     req.Prompt,
		Execution: exec,
		Metadata:  meta,
		CreatedAt: core.Now(),
		Version:   1,
	}
	accepted, err := t.State.TransitionTo(core.TaskAccepted)
	if err != nil {
		return nil, err
	}
	t.State, t.AcceptedAt = accepted, nowPtr()
	if how.edit != nil {
		how.edit(t)
	}
	if err := sp.exec.srv.turns.create(ctx, t, nil); err != nil {
		return nil, err
	}
	if err := sp.exec.start(context.WithoutCancel(ctx), t); err != nil {
		return nil, err
	}
	return &runtime.SpawnResult{
		SessionID: sess.ID, TaskID: t.ID, Name: name, Host: "local",
		ProjectDir: workspace, Status: "started", Worktree: wtPath, Mode: mode,
	}, nil
}

// madeBefore finds the session a start that a crash cut short had already
// made; nil when there is none.
func (sp *spawner) madeBefore(ctx context.Context, id string) (*core.Agent, *core.Session, error) {
	if id == "" {
		return nil, nil, nil
	}
	sess, err := sp.exec.srv.Store.GetSession(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, errs.Errorf("load session %s: %w", id, err)
	}
	agent, err := sp.exec.srv.Store.GetAgent(ctx, sess.AgentID)
	if err != nil {
		return nil, nil, errs.Errorf("load agent %s: %w", sess.AgentID, err)
	}
	return agent, sess, nil
}

// resolveDir is the spawned session's project folder: absolute, ~/…, or
// relative to the spawner's project. It must be an existing directory.
func (sp *spawner) resolveDir(dir string) (string, error) {
	base := sp.task.Metadata[ProjectDirKey]
	dir = strings.TrimSpace(dir)
	switch {
	case dir == "":
		if base == "" {
			return "", errors.New("project_dir is required: this session has no project folder to default to")
		}
		dir = base
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errs.Errorf("project_dir %q: %w", dir, err)
		}
		dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
	case !filepath.IsAbs(dir):
		if base == "" {
			return "", errs.Errorf("project_dir %q is relative and this session has no project folder; give an absolute path", dir)
		}
		dir = filepath.Join(base, dir)
	}
	dir = filepath.Clean(dir)
	fi, err := os.Stat(dir)
	if err != nil {
		return "", errs.Errorf("project_dir %s does not exist (spawn_session does not create folders)", dir)
	}
	if !fi.IsDir() {
		return "", errs.Errorf("project_dir %s is not a directory", dir)
	}
	return dir, nil
}

// newAgent is the spawned session's own agent, as `onlybash --bg` creates
// one: the daemon's default provider and model unless the call names a
// model ("model" or "provider/model"). createdBy is the session it is created
// for, so purging that session can delete the agent (PRD-035).
func (sp *spawner) newAgent(ctx context.Context, modelRef, createdBy string) (*core.Agent, error) {
	s := sp.exec.srv
	provider, modelName := "", strings.TrimSpace(modelRef)
	if cfg := s.settings(); cfg != nil {
		provider = cfg.Provider
		if i := strings.Index(modelName, "/"); i > 0 {
			if key, _, ok := cfg.LookupProvider(modelName[:i]); ok {
				provider, modelName = key, modelName[i+1:]
			}
		}
	}
	if modelName == "" && s.providers != nil {
		modelName = s.providers.DefaultModel(ctx, provider)
	}
	now := core.Now()
	ag := &core.Agent{
		ID:        core.NewID(core.PrefixAgent),
		Name:      "onlybash-cli",
		Model:     modelName,
		Provider:  provider,
		Runtime:   core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(),
		Labels:    map[string]string{"auto": "true", "auto_kind": "spawn", "created_by": createdBy},
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.Store.CreateAgent(ctx, ag); err != nil {
		return nil, errs.Errorf("create agent: %w", err)
	}
	return ag, nil
}

// newSession creates the background project session, as POST
// /v1/agents/{id}/sessions and PATCH background do for `onlybash --bg`.
func (sp *spawner) newSession(ctx context.Context, agent *core.Agent, workspace, title string, origin *core.SpawnOrigin, id string) (*core.Session, error) {
	s := sp.exec.srv
	now := core.Now()
	machine, transport, ttl := "machine-local", "memory", 30*time.Second
	if s.Config != nil {
		machine, transport = s.Config.MachineID, s.Config.Transport
		if s.Config.LeaseTTL > 0 {
			ttl = s.Config.LeaseTTL
		}
	}
	sess := &core.Session{
		ID:         id,
		AgentID:    agent.ID,
		Background: true,
		Title:      title,
		MachineID:  machine,
		Runtime:    core.RuntimeFreehand,
		Model:      agent.Model,
		Provider:   agent.Provider,
		Status:     core.SessionRunning,
		Resources: core.Resources{
			MaxTokens:  agent.Execution.MaxTokens,
			MaxRuntime: agent.Execution.MaxRuntimeSec,
			MaxCost:    agent.Execution.MaxBudgetUSD,
			StartedAt:  now,
		},
		Workspace:    workspace,
		Capabilities: agent.Capabilities,
		LeaseExpiry:  now.Add(ttl),
		HeartbeatAt:  now,
		Version:      1,
		CreatedAt:    now,
		UpdatedAt:    now,
		SpawnedBy:    origin,
	}
	sess.Endpoint = core.Endpoint{Transport: transport, Subject: core.SubjectFor(sess.ID)}
	if err := s.Store.CreateSession(ctx, sess); err != nil {
		return nil, errs.Errorf("create session: %w", err)
	}
	if s.Fabric != nil {
		if err := s.Fabric.Registry().Register(ctx, sess, ttl); err != nil {
			slog.Warn("register spawned session", "session_id", sess.ID, "err", err)
		}
	}
	if sp.exec.onChange != nil {
		sp.exec.onChange(api.Notification{Type: "session.changed", SessionID: sess.ID, AgentID: sess.AgentID})
	}
	return sess, nil
}

// findSpawned is the session an earlier attempt of the same tool call
// started.
func (sp *spawner) findSpawned(ctx context.Context, toolCallID string) *runtime.SpawnResult {
	sessions, err := sp.exec.srv.Store.ListSessions(ctx, store.SessionFilter{SpawnedBy: sp.session.ID})
	if err != nil {
		return nil
	}
	for _, s := range sessions {
		if s.SpawnedBy == nil || s.SpawnedBy.ToolCallID != toolCallID {
			continue
		}
		res := &runtime.SpawnResult{SessionID: s.ID, Name: s.Title, Host: "local", ProjectDir: s.Workspace, Status: "started", Existing: true}
		if first := firstTopTask(sp.topTasks(ctx, s.ID)); first != nil {
			res.TaskID = first.ID
		}
		return res
	}
	return nil
}

// mine lists the sessions this run's conversation spawned (any session of
// the conversation counts as the spawner, so a subagent's spawns and the
// main agent's are one family), newest first.
func (sp *spawner) mine(ctx context.Context) ([]*core.Session, error) {
	st := sp.exec.srv.Store
	all, err := st.ListSessions(ctx, store.SessionFilter{})
	if err != nil {
		return nil, err
	}
	convo := conversationID(ctx, st, sp.session.ID, sp.task)
	same := map[string]bool{sp.session.ID: true, convo: true}
	checked := map[string]bool{}
	var out []*core.Session
	for _, s := range all {
		if s.SpawnedBy == nil {
			continue
		}
		from := s.SpawnedBy.SessionID
		if !checked[from] {
			checked[from] = true
			if conversationID(ctx, st, from, nil) == convo {
				same[from] = true
			}
		}
		if same[from] {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// resolve finds one of mine by id, name, or unique name prefix.
func (sp *spawner) resolve(ctx context.Context, ref string) (*core.Session, error) {
	list, err := sp.mine(ctx)
	if err != nil {
		return nil, err
	}
	want := strings.ToLower(strings.TrimSpace(ref))
	for _, s := range list {
		if strings.ToLower(s.ID) == want {
			return s, nil
		}
	}
	if hub := sp.exec.srv.remote; hub != nil {
		// "host:name|id": a session started on another host.
		if host, rest, ok := hub.parseMirrorRef(strings.TrimSpace(ref)); ok {
			return pickMirror(list, host, rest)
		}
	}
	var hits []*core.Session
	for _, s := range list {
		if s.Title != "" && strings.ToLower(s.Title) == want {
			hits = append(hits, s)
		}
	}
	if len(hits) == 0 {
		for _, s := range list {
			if want != "" && s.Title != "" && strings.HasPrefix(strings.ToLower(s.Title), want) {
				hits = append(hits, s)
			}
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		if _, gerr := sp.exec.srv.Store.GetSession(ctx, ref); gerr == nil {
			return nil, errs.Errorf("session %s was not started from this conversation; session_status only reaches sessions you spawned", ref)
		}
		return nil, errs.Errorf("no session called %q among the sessions you spawned; call session_status action=list", ref)
	default:
		return nil, errs.Errorf("%q names %d of your sessions; use the session id", ref, len(hits))
	}
}

func (sp *spawner) topTasks(ctx context.Context, sessionID string) []*core.Task {
	tasks, err := sp.exec.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return nil
	}
	var out []*core.Task
	for _, t := range tasks {
		if t.ParentTaskID == "" {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func firstTopTask(ts []*core.Task) *core.Task {
	if len(ts) == 0 {
		return nil
	}
	return ts[0]
}

// describe builds session_status's view of s from its tasks and their
// completion events; no model call.
func (sp *spawner) describe(ctx context.Context, s *core.Session) *runtime.SpawnedSession {
	if s.Remote != nil {
		return describeMirror(s)
	}
	out := &runtime.SpawnedSession{
		SessionID: s.ID, Name: s.Title, Host: "local", ProjectDir: s.Workspace,
		Status: "idle", StartedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
	if s.SpawnedBy != nil {
		out.SpawnedBy = s.SpawnedBy.SessionID
	}
	tasks := sp.topTasks(ctx, s.ID)
	for _, t := range tasks {
		if !t.State.Terminal() {
			out.CurrentTask = t.ID
		}
		if ts := taskTime(t); ts.After(out.UpdatedAt) {
			out.UpdatedAt = ts
		}
		tokens, cost, turns := taskUsage(ctx, sp.exec.srv.Store, t.ID)
		out.Tokens += tokens
		out.CostUSD += cost
		out.Turns += turns
	}
	if len(tasks) > 0 {
		last := tasks[len(tasks)-1]
		out.LastTaskState = string(last.State)
		switch last.State {
		case core.TaskCancelled:
			out.Status = "stopped"
		case core.TaskFailed:
			out.Status = "failed"
		}
	}
	if out.CurrentTask != "" {
		out.Status = "running"
	}
	return out
}

func taskTime(t *core.Task) time.Time {
	if t.FinishedAt != nil {
		return *t.FinishedAt
	}
	if t.StartedAt != nil {
		return *t.StartedAt
	}
	return t.CreatedAt
}

// taskUsage reads a task's totals from its task.completed event.
func taskUsage(ctx context.Context, st store.Store, taskID string) (tokens int64, cost float64, turns int) {
	events, err := st.ListEvents(ctx, taskID, 0, 0)
	if err != nil {
		return 0, 0, 0
	}
	for _, ev := range events {
		if ev.Type != "task.completed" {
			continue
		}
		tokens = int64(numberOf(ev.Data["tokens"]))
		cost = numberOf(ev.Data["cost_usd"])
		turns = int(numberOf(ev.Data["turns"]))
		if turns == 0 {
			turns = int(numberOf(ev.Data["turn"]))
		}
	}
	return tokens, cost, turns
}

//go:noinline
func numberOf(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	case float32:
		return float64(n)
	}
	return 0
}

func (sp *spawner) Status(ctx context.Context, ref string) (*runtime.SpawnedSession, error) {
	s, err := sp.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if s.Remote != nil && s.Remote.Via == mirrorViaFabric {
		return describeMirror(s), nil
	}
	if s.Remote != nil {
		return sp.remoteStatus(ctx, s), nil
	}
	return sp.describe(ctx, s), nil
}

func (sp *spawner) List(ctx context.Context) ([]runtime.SpawnedSession, error) {
	list, err := sp.mine(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]runtime.SpawnedSession, 0, len(list))
	for _, s := range list {
		out = append(out, *sp.describe(ctx, s))
	}
	return out, nil
}

func (sp *spawner) Stop(ctx context.Context, ref string) (out *runtime.SpawnedSession, err error) {
	s, err := sp.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if s.Remote != nil && s.Remote.Via == mirrorViaFabric {
		return sp.fabricStop(ctx, s)
	}
	if s.Remote != nil {
		return sp.remoteStop(ctx, s)
	}
	stopped := false
	for _, t := range sp.topTasks(ctx, s.ID) {
		if t.State.Terminal() {
			continue
		}
		stopped = true
		if sp.exec.Tracked(t.ID) {
			sp.exec.Cancel(t.ID)
			continue
		}
		// Not running in this process (left over from a restart): record
		// it cancelled so the session reads as stopped.
		t.Error = "cancelled"
		if err := sp.exec.transition(ctx, t, core.TaskCancelled); err != nil {
			slog.Warn("stop spawned session task", "task_id", t.ID, "err", err)
		}
	}
	// A command in the background would go on, and wake the session at its end.
	commands := sp.exec.stopTree(ctx, s.ID)
	defer func() {
		if out != nil && commands > 0 {
			out.Status, out.StoppedCommands = "stopped", commands
		}
	}()
	if stopped {
		// The executor records the cancellation when the run unwinds.
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if d := sp.describe(ctx, s); d.CurrentTask == "" {
				return d, nil
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return sp.describe(ctx, s), nil
}

func (sp *spawner) Output(ctx context.Context, ref string, limit int) (map[string]any, error) {
	s, err := sp.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if s.Remote != nil && s.Remote.Via == mirrorViaFabric {
		return fabricOutput(s), nil
	}
	if s.Remote != nil {
		return sp.remoteOutput(ctx, s, limit)
	}
	desc := sp.describe(ctx, s)
	out := map[string]any{"session": desc}
	ws, err := sp.exec.workspace(s)
	if err == nil {
		if tr, lerr := sp.exec.srv.transcripts.Open(filepath.Join(ws, "memory", "transcript.json")); lerr == nil {
			entries := tr.Entries()
			if len(entries) > limit {
				entries = entries[len(entries)-limit:]
			}
			rows := make([]map[string]any, 0, len(entries))
			for _, e := range entries {
				row := map[string]any{"role": e.Role}
				if c := strings.TrimSpace(e.Content); c != "" {
					row["content"] = capText(c, outputEntryMax)
				}
				if e.Name != "" {
					row["tool"] = e.Name
				}
				if len(e.ToolCalls) > 0 {
					names := make([]string, 0, len(e.ToolCalls))
					for _, c := range e.ToolCalls {
						names = append(names, c.Name)
					}
					row["tool_calls"] = names
				}
				rows = append(rows, row)
			}
			out["entries"] = rows
			out["total_entries"] = tr.Len()
		}
	}
	tasks := sp.topTasks(ctx, s.ID)
	if len(tasks) > 0 {
		last := tasks[len(tasks)-1]
		if last.Result != "" {
			out["last_result"] = capText(last.Result, noticeAnswerMax)
		}
		if last.Error != "" {
			out["last_error"] = last.Error
		}
	}
	return out, nil
}

//go:noinline
func capText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "… (truncated)"
}

// notifySpawner tells the session that spawned this one that one of its
// turns ended (PRD-010): before its next model call, or in a turn the daemon
// starts for it when it is idle (see deliverNotice).
func (e *Executor) notifySpawner(ctx context.Context, task *core.Task, session *core.Session, outcome, text string) {
	if task.ParentTaskID != "" || session == nil || session.SpawnedBy == nil || !session.SpawnedBy.Notify {
		return
	}
	e.tellTurnEnded(ctx, session.SpawnedBy.SessionID, session.SpawnedBy.TaskID, task.ID, session, outcome, text)
}

// tellTurnEnded tells the session to that a turn of session ended. fallback
// is the task that shows it when to runs none ("" is its newest).
func (e *Executor) tellTurnEnded(ctx context.Context, to, fallback, taskID string, session *core.Session, outcome, text string) {
	name := session.Title
	if name == "" {
		name = session.ID
	}
	var b calls.Builder
	fmt.Fprintf(&b, "Session %q (%s) finished its turn: %s.\n", name, session.ID, outcome)
	if text = strings.TrimSpace(text); text != "" {
		b.WriteString(runtime.ScanReport(capText(text, noticeAnswerMax)))
		b.WriteString("\n")
	}
	// Information, not a request: a notice that asks for a reply makes the
	// spawner message the session, which ends another turn and sends
	// another notice.
	fmt.Fprintf(&b, "This is a status update; no reply is needed. Only if you want more from it: send_message to=%q continues it", session.ID)
	if by := session.SpawnedBy; by != nil && by.SessionID == to {
		b.WriteString(", session_status follows or stops it")
	}
	b.WriteString(".")
	e.deliverNotice(ctx, to, fallback, session, b.String(), map[string]any{
		"session_id": session.ID, "name": session.Title, "task_id": taskID, "outcome": outcome, "summary": firstLine(text, 200),
	})
}

// deliverNotice puts a notice about or from session before the session to:
// queued for its next model call. When it is idle, a wake follows (settings
// notifySpawner "wake", the default: PRD-065's turns, with their limit), or a
// turn at once ("turn"), or nothing before its next prompt ("queue"). data is
// the event that shows it. It reports false
// when the session to is gone.
func (e *Executor) deliverNotice(ctx context.Context, to, fallback string, session *core.Session, notice string, data map[string]any) bool {
	if session.Remote != nil && e.srv.remote != nil {
		if _, err := e.srv.Store.GetSession(ctx, to); err == nil && e.srv.remote.gate.hold(to, fallback, session, notice, data, func(h *heldNotices) { e.tellHeld(to, h) }) {
			return true
		}
	}
	return e.deliverNow(ctx, to, fallback, session, notice, data)
}

// deliverNow is deliverNotice for what is not held back.
func (e *Executor) deliverNow(ctx context.Context, to, fallback string, session *core.Session, notice string, data map[string]any) bool {
	s := e.srv
	ctx = context.WithoutCancel(ctx)
	spawnerSession, err := s.Store.GetSession(ctx, to)
	if err != nil {
		slog.Info("nobody to tell; notice dropped", "session_id", session.ID, "to", to)
		return false
	}
	s.noteUse(to)
	str := func(key string) string { v, _ := data[key].(string); return v }
	row := core.SessionNotice(str("kind"), cmp.Or(str("name"), session.ID), str("outcome"), str("summary")) // as inbox.go of the terminal draws it
	delivery, mode := "queued", config.NotifySpawnerMode(taskFlag(newestTopLevelTask(ctx, s.Store, spawnerSession.ID)))
	busy := sessionBusy(ctx, s.Store, spawnerSession.ID)
	if mode == "turn" && !busy {
		r := &recipient{Recipient: runtime.Recipient{Name: spawnerSession.Title, SessionID: spawnerSession.ID}}
		if ts := (&spawner{exec: e}).topTasks(ctx, spawnerSession.ID); len(ts) > 0 {
			r.last = ts[len(ts)-1]
			r.agentID = r.last.AgentID
		}
		// Checked again under the gate: two notices at once start one turn.
		idle := func() error {
			if sessionBusy(ctx, s.Store, spawnerSession.ID) {
				return errSessionBusy
			}
			return nil
		}
		if _, err := e.startTurnWith(ctx, r, notice, session.ID, turnStart{admit: idle}); err == nil {
			delivery = "turn"
		} else {
			slog.Info("start spawner turn for notice", "spawner", spawnerSession.ID, "err", err)
			s.shells.Notify(spawnerSession.ID, notice, row)
		}
	} else if mode == "wake" {
		s.shells.NotifyWake(spawnerSession.ID, notice, row)
	} else {
		s.shells.Notify(spawnerSession.ID, notice, row)
	}
	if !busy && delivery == "queued" && (mode != "wake" || s.turns.WakeHeld(ctx, spawnerSession.ID)) {
		data["held"] = true // the agent hears of it with the next prompt only
	}
	// On the spawner's running turn when it has one, so a terminal
	// following that turn shows the notice row; else on the turn that
	// spawned the session.
	eventTask := fallback
	if ts := (&spawner{exec: e}).topTasks(ctx, spawnerSession.ID); len(ts) > 0 {
		if last := ts[len(ts)-1]; eventTask == "" || !last.State.Terminal() {
			eventTask = last.ID
		}
	}
	if spawnerTask, terr := s.Store.GetTask(ctx, eventTask); terr == nil {
		data["delivery"] = delivery
		e.recordEvent(ctx, spawnerTask, spawnerSession, core.Event{Type: "session.notice_delivered", Data: data})
	}
	return true
}

// sessionBusy reports whether a session has a top-level task still running.
func sessionBusy(ctx context.Context, st store.Store, sessionID string) bool {
	tasks, err := st.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, NoTexts: true})
	if err != nil {
		return false
	}
	for _, t := range tasks {
		if t.ParentTaskID == "" && !t.State.Terminal() {
			return true
		}
	}
	return false
}

// firstLine is s's first non-empty line, cut to n bytes.
func firstLine(s string, n int) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return capText(l, n)
		}
	}
	return ""
}
