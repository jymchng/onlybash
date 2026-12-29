package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// delegator lets a running agent create subagents: it resolves (or creates) the
// requested child agent, runs the subtask in a fresh child session with its own
// budget and sandbox, and returns the child's final answer. A child never
// inherits the parent's credentials, transcript or permissions — it gets its own
// scoped agent configuration, as the PRD requires.
//
// One delegator is installed per run and is safe for concurrent use: the task
// tool dispatches non-waiting delegations from goroutines, so Delegate may run
// several times at once. depth is immutable for the life of the delegator, which
// is how the recursion cap survives crossing goroutine boundaries.
type delegator struct {
	exec   *Executor
	parent *core.Task // a copy: a subagent can outlive the parent's run
	depth  int
	fork   bool // the child has a copy of the conversation (/subtask)
	// program: no person sent the /subtask, but a program that an agent started.
	program bool
}

func (e *Executor) delegatorFor(task *core.Task, depth int) *delegator {
	parent := *task
	return &delegator{exec: e, parent: &parent, depth: depth}
}

// maxDelegationDepth bounds recursive subagent creation:
// ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH (Claude Code's
// CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH), else 3.
var maxDelegationDepth = func() int {
	if n, ok := envvar.Digits(envvar.SpawnDepth); ok && n > 0 {
		return n
	}
	return 3
}()

var _ runtime.Delegator = (*delegator)(nil)

// stopped reports whether the parent was cancelled. A person at the prompt who
// stops a turn keeps its subagents.
func (d *delegator) stopped(ctx context.Context) bool {
	if d.fork || d.parent.Metadata[InteractiveKey] == "true" {
		return false
	}
	t, err := d.exec.srv.Store.GetTask(ctx, d.parent.ID)
	return err == nil && t.State == core.TaskCancelled
}

// scriptKey names, on a subagent's task and in the event of its start, the
// workflow script (PRD-081) that it works for.
const scriptKey = "workflow_script"

// Delegate implements runtime.Delegator.
func (d *delegator) Delegate(ctx context.Context, agentRef, input string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	var child *core.Agent
	var def *childDefinition
	var warning string
	var err error
	opts := runtime.DelegationOptionsFrom(ctx)
	if d.depth >= maxDelegationDepth && !opts.Hook { // that one starts no other
		return "", errs.Errorf("delegation depth limit (%d) exceeded", maxDelegationDepth)
	}
	if opts.Script == "" {
		opts.Script = d.parent.Metadata[scriptKey]
	}
	if !opts.Placed && opts.Teammate == "" && opts.Script == "" {
		defer d.exec.place(d.main(ctx), 0)()
	}
	if d.fork {
		child, err = d.forkAgent(ctx)
	} else {
		child, def, warning, err = d.childFor(ctx, agentRef, input, &opts)
	}
	if err != nil {
		return "", err
	}
	// The call may have named it by its id. With settings that cannot be read
	// the child's own run stops, and its end says why.
	if perms, err := taskPermissionSettings(d.parent); err == nil {
		if rule, from := taskPermissionRules(d.parent, perms).RefusesAgent(child.Name); rule != "" {
			return "", errs.Errorf("the rule %q in %s refuses the subagent %s", rule, from, child.Name)
		}
	}

	if !d.fork && !opts.Hook && !mayStart(d.parent, child.Name) {
		return "", errs.Errorf("the agent %s may start only: %s", d.parent.Metadata[agentDefinitionKey], strings.ReplaceAll(d.parent.Metadata[agentTypesKey], "\n", ", "))
	}

	// The child task is its own top-level task in the store, linked to the
	// parent for traceability.
	if opts.Teammate != "" {
		opts.Isolation = "none" // it works beside the lead, turn after turn
	}
	if def != nil && opts.Isolation == "" {
		opts.Isolation = def.isolation
	}
	if opts.Skill != nil && opts.Isolation == "" {
		opts.Isolation = "none" // it is about what is in this folder now
	}
	childID := core.NewID(core.PrefixTask)
	meta := map[string]string{}
	if d.fork {
		meta = forkMetadata(d.parent)
		if d.program {
			meta[core.MetaFromProgram] = "true"
		}
	}
	meta["delegated"] = "true"
	if dir := d.parent.Metadata[ProjectDirKey]; dir != "" {
		meta[ProjectDirKey] = dir // the child works on the same project
	}
	if dir := d.parent.Metadata[SettingsDirKey]; dir != "" {
		meta[SettingsDirKey] = dir // and under the same settings
	}
	inheritRestrictions(meta, d.parent)
	inheritCeiling(meta, d.parent, d.exec.srv.modes)
	// In a git project the child gets its own worktree, so agents working
	// at once do not trample each other (Claude Code's isolation).
	var wt *worktree
	shared := "" // why it has none
	on, _ := taskSwitches(d.parent)
	if dir := projectWorkdir(d.parent); dir != "" && opts.Isolation != "none" &&
		(opts.Isolation == "worktree" || on.SubagentWorktrees) {
		id := strings.ToLower(childID)
		session, serr := d.exec.srv.Store.GetSession(ctx, d.parent.SessionID)
		if errors.Is(serr, store.ErrNotFound) {
			session, serr = &core.Session{ID: d.parent.SessionID}, nil
		}
		if serr != nil {
			return "", serr
		}
		w, werr := d.exec.makeWorktree(ctx, d.parent, session, dir, "agent-"+id[len(id)-8:], ownBranch("agent-"+id[len(id)-8:]), func(kind string, data map[string]any) {
			d.exec.recordEvent(ctx, d.parent, session, core.Event{Type: kind, Data: data})
		})
		switch {
		case werr == nil:
			wt = w
			d.exec.trees.enter(w.Path)
			meta[SettingsDirKey] = settingsDir(d.parent)
			meta[ProjectDirKey] = w.Dir
			meta["worktree"] = w.Path
			meta["worktree_branch"] = w.Branch
		case opts.Isolation == "worktree" || errors.Is(werr, errHookedWorktree):
			return "", errs.Errorf("isolation worktree: %w", werr)
		default:
			slog.Info("subagent works without a worktree", "dir", dir, "err", werr)
			if _, err := git(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}"); err == nil {
				shared = "it works in " + dir + " like the conversation, because git could not make a worktree for it: " + lastReason(werr)
			}
		}
	}
	if wt == nil {
		leave, err := d.exec.enterTree(ctx, meta, false)
		if err != nil {
			return "", err
		}
		defer leave() // its parent's
	}
	if opts.Description != "" {
		meta["description"] = opts.Description
	}
	if opts.Background {
		meta["background"] = "true"
		meta[runtime.UnattendedKey] = "true"
	}
	for _, k := range []string{runtime.UnattendedKey, runtime.SkipCriticalRmKey, runtime.SkipMountedRmKey, fallbackModelKey} {
		if v := d.parent.Metadata[k]; v != "" {
			meta[k] = v
		}
	}
	if d.parent.Metadata[InteractiveKey] == "true" || d.parent.Metadata[PromptUserKey] == "true" || d.parent.Metadata[core.MetaPromptHost] == "true" {
		meta[PromptUserKey] = "true" // its permission prompts reach the person
	}
	if d.parent.Metadata[NoApprovalQueueKey] == "true" {
		meta[NoApprovalQueueKey] = "true"
	}
	// The child works under the parent's current permission mode, as
	// Claude Code's subagents do.
	childExec := child.Execution
	if d.fork {
		childExec = d.parent.Execution // with the budget of a turn
	}
	childExec.PermissionMode = d.parent.Execution.PermissionMode
	if m, ok := d.exec.srv.modes.Get(d.parent.SessionID); ok {
		childExec.PermissionMode = m
	}
	if def != nil {
		def.restrict(meta, &childExec)
	}
	if opts.Skill != nil {
		d.forkedSkill(meta, opts.Skill)
	}
	if opts.Hook {
		d.forHook(meta, &childExec)
	}
	runsOn, _ := d.exec.srv.runModel(ctx, child.Provider, child.Model, nil)
	meta["model"] = runsOn // clients name it
	if opts.Script != "" {
		meta[scriptKey] = opts.Script
	}
	if opts.Schema != "" {
		meta["json_schema"] = opts.Schema
	}
	if opts.MaxTurns > 0 {
		meta[agentTurnsKey] = strconv.Itoa(opts.MaxTurns)
	}
	if !d.fork {
		d.setEffort(ctx, meta, &opts, child)
	}
	childTask := &core.Task{
		ID:           childID,
		AgentID:      child.ID,
		ParentTaskID: d.parent.ID,
		State:        core.TaskCreated,
		Input:        input,
		Execution:    childExec,
		Metadata:     meta,
		CreatedAt:    core.Now(),
		Version:      1,
	}
	accepted, terr := childTask.State.TransitionTo(core.TaskAccepted)
	if terr != nil {
		return "", terr
	}
	childTask.State = accepted
	childTask.AcceptedAt = nowPtr()
	teams, mate := d.exec.srv.teams, ""
	if opts.Teammate != "" {
		// Its conversation has an id before it begins, so that others can
		// write to it at once.
		mate = core.NewID(core.PrefixSession)
		if err := teams.join(d.parent.SessionID, opts.Teammate, mate, childID); err != nil {
			return "", err
		}
		childTask.SessionID, meta[teammateKey], meta["new_session_id"] = mate, opts.Teammate, "true"
	}
	ctx, untrack := d.exec.trackChild(ctx, childTask.ID)
	if ctx.Err() != nil && d.exec.stopping() {
		untrack()
		if wt != nil {
			_ = d.exec.leaveTree(ctx, wt)
		}
		return "", errs.Errorf("the server is stopping")
	}
	if err := d.exec.srv.Store.CreateTask(ctx, childTask); err != nil {
		untrack()
		teams.quit(mate)
		if wt != nil {
			_ = d.exec.leaveTree(ctx, wt)
		}
		return "", errs.Errorf("create child task: %w", err)
	}
	_ = d.exec.srv.Store.AppendEvent(ctx, &core.Event{
		ID: core.NewID(core.PrefixEvent), TaskID: childTask.ID,
		Type: "task.accepted", At: core.Now(),
		Data: map[string]any{"parent_task_id": d.parent.ID, "delegated": true},
	})
	if opts.Started != nil {
		opts.Started(childTask)
	}
	if d.stopped(ctx) || mate != "" && teams.of(mate) == nil {
		// Who stopped the parent may have looked for its subagents before
		// this one was there to be seen.
		d.exec.Cancel(childTask.ID)
	}

	// Announce the child on the parent's stream so clients can show it at
	// once, without polling for it.
	ran := make(chan struct{})
	defer func() { // last: the run and what is told about it have ended
		go func() {
			<-ran
			untrack()
			d.exec.teammateOver(mate, childID, false)
			d.exec.srv.turns.deliver(childTask.SessionID)
		}()
	}()
	started := time.Now()
	startData := map[string]any{"depth": d.depth + 1, "model": runsOn}
	var warnings []string
	if def != nil {
		startData["definition"] = def.name
		if c := def.meta[agentColorKey]; c != "" {
			startData["color"] = c
		}
		warnings = def.warnings
	}
	if warning != "" {
		warnings = append(warnings, warning)
	}
	if shared != "" {
		warnings = append(warnings, shared)
	}
	if len(warnings) > 0 {
		startData["warnings"] = warnings
	}
	if wt != nil {
		startData["worktree"] = wt.Path
		startData["worktree_branch"] = wt.Branch
	}
	d.announce(ctx, "subagent.started", childTask, child, opts, startData)
	progress, cancelled := &childProgress{}, false
	ctx = withChildObserver(ctx, func(ev core.Event) {
		if fields, ok := progress.observe(ev); ok {
			d.announce(ctx, "subagent.progress", childTask, child, opts, fields)
		}
	})
	defer func() {
		final := map[string]any{"elapsed_ms": max(0, time.Since(started).Milliseconds())}
		for k, v := range progress.totals() {
			final[k] = v
		}
		if stored, serr := d.exec.srv.Store.GetTask(context.WithoutCancel(ctx), childTask.ID); serr == nil {
			final["state"] = string(stored.State)
			if cancelled && !stored.State.Terminal() {
				final["state"] = string(core.TaskCancelled) // its run is about to note that
			}
			if stored.Error != "" {
				final["error"] = stored.Error
			}
			name := child.Name
			if opts.Teammate != "" {
				name = opts.Teammate
			}
			main := d.exec.conversation(context.WithoutCancel(ctx), d.parent, &core.Session{ID: d.parent.SessionID})
			if n := d.exec.srv.modes.HandUp(stored.SessionID, main, name, projectWorkdir(d.parent), d.depth == 0); n > 0 {
				final["blocked"] = n
			}
		}
		d.announce(ctx, "subagent.finished", childTask, child, opts, final)
	}()

	// Run the child synchronously in a fresh execution context so a cancelled
	// parent cancels the child too, and record the result against the child
	// task with the same state machine the executor uses for parents.
	done := make(chan runOutcome, 1)
	go func() {
		// Passed on once the run has let go of its task, so whoever hears of
		// the end can resume it.
		out := make(chan runOutcome, 1)
		d.exec.executeTracked(ctx, childTask, child, d.depth+1, out)
		close(ran)
		done <- <-out
	}()
	select {
	case <-ctx.Done():
		cancelled = true
		if mate != "" && teams.of(mate) == nil {
			return "", runtime.ErrTeamEnded
		}
		d.giveBack(ctx, childTask, child)
		if wt != nil {
			return "", d.exec.keepTree(ctx, wt, ctx.Err())
		}
		return "", ctx.Err()
	case out := <-done:
		cancelled = errors.Is(out.err, runtime.ErrCancelled) || errors.Is(out.err, context.Canceled)
		if out.err != nil && mate != "" && teams.of(mate) == nil {
			return "", runtime.ErrTeamEnded
		}
		if out.err != nil {
			d.giveBack(ctx, childTask, child)
			if wt != nil {
				return "", d.exec.keepTree(ctx, wt, out.err)
			}
			return "", out.err
		}
		// A child whose run reported no error can still have been recorded as
		// FAILED when a post-run step (e.g. the completion transition) failed.
		// Surface the persisted error rather than handing the parent an empty
		// answer.
		if stored, serr := d.exec.srv.Store.GetTask(ctx, childTask.ID); serr == nil && stored.State == core.TaskFailed {
			err := errs.Errorf("child task %s failed", childTask.ID)
			if stored.Error != "" {
				err = errs.Errorf("%w: %s", err, stored.Error)
			}
			if wt != nil {
				err = d.exec.keepTree(ctx, wt, err)
			}
			return "", err
		}
		if wt != nil {
			if note := d.exec.leaveTree(ctx, wt); note != "" && opts.Schema == "" {
				return out.output + "\n\n" + note, nil
			}
		}
		if shared != "" && opts.Schema == "" {
			return out.output + "\n\nThis subagent had no worktree of its own: " + shared, nil
		}
		return out.output, nil
	}
}

// announce records a subagent lifecycle event on the PARENT task, so the
// parent's event stream reports its children's lifecycle.
func (d *delegator) announce(ctx context.Context, typ string, childTask *core.Task, child *core.Agent, opts runtime.DelegationOptions, extra map[string]any) {
	data := map[string]any{
		"child_task_id": childTask.ID,
		"agent_id":      child.ID,
		"agent_name":    child.Name,
		"description":   opts.Description,
		"background":    opts.Background,
	}
	if opts.Teammate != "" {
		data["teammate"] = opts.Teammate
	}
	if opts.Script != "" {
		data[scriptKey] = opts.Script
	}
	if opts.ToolCallID != "" {
		data["tool_call_id"] = opts.ToolCallID
	}
	for k, v := range extra {
		data[k] = v
	}
	ctx = context.WithoutCancel(ctx)
	// A background child can outlive the parent's run, whose goroutine writes
	// the state of d.parent: take the saved one.
	parent := &core.Task{ID: d.parent.ID, AgentID: d.parent.AgentID, State: core.TaskRunning}
	if stored, err := d.exec.srv.Store.GetTask(ctx, parent.ID); err == nil {
		parent.State = stored.State
	}
	d.exec.recordEvent(ctx, parent, nil, core.Event{Type: typ, Data: data})
}

// runOutcome carries the result of a child run across goroutines.
type runOutcome struct {
	output string
	err    error
}

// resolveChild finds an agent by id or by the unique name a person gave it,
// then an agent definition file (PRD-066); when nothing matches, the ref names
// a new subagent with the parent's configuration. The definition is nil unless
// one was used. A new subagent is not in the store yet: alike has the agents
// of its name there, and is nil for one that is.
func (d *delegator) resolveChild(ctx context.Context, agentRef, input string) (child *core.Agent, def *childDefinition, alike []*core.Agent, err error) {
	if ag, err := d.exec.srv.Store.GetAgent(ctx, agentRef); err == nil {
		return ag, nil, nil, nil
	}
	agents, err := d.exec.srv.Store.ListAgents(ctx, store.AgentFilter{Name: agentRef})
	if err != nil {
		return nil, nil, nil, errs.Errorf("look up agent %q: %w", agentRef, err)
	}
	// A name finds an agent a person created. Automatic ones belong to the
	// run that made them: see reusable below.
	var made []*core.Agent
	for _, a := range agents {
		if a.Labels["auto"] != "true" {
			made = append(made, a)
		}
	}
	if len(made) == 1 {
		return made[0], nil, nil, nil
	}
	file, err := d.exec.agents(d.parent).Find(agentRef)
	if err != nil {
		return nil, nil, nil, err
	}
	// Anything else names a new subagent, except an id of another kind:
	// a session or task is not an agent to delegate to.
	for _, p := range []string{core.PrefixSession, core.PrefixTask, core.PrefixApproval, core.PrefixMessage} {
		if file == nil && strings.HasPrefix(agentRef, p) {
			return nil, nil, nil, errs.Errorf("agent_id %q is not an agent: give an existing agent's id or name, or a short name for a new subagent; to message a session, use send_message", agentRef)
		}
	}

	// Spawn a child agent: clone the parent's execution and sandbox policy so
	// the subagent is bounded at least as tightly as its parent.
	parent, modelName, providerName, err := d.parentModel(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	child = &core.Agent{
		ID:           core.NewID(core.PrefixAgent),
		Name:         agentRef,
		Description:  fmt.Sprintf("Subagent spawned by %s (%s)", parent.Name, d.parent.ID),
		Model:        subagentModel(modelName),
		Provider:     providerName,
		Runtime:      core.RuntimeFreehand,
		Capabilities: parent.Capabilities,
		Execution:    childExecution(parent.Execution, input),
		Sandbox:      parent.Sandbox,
		Labels:       map[string]string{"delegated": "true", "parent": parent.ID, "auto": "true", "auto_kind": "subagent"},
		Version:      1,
		CreatedAt:    core.Now(),
		UpdatedAt:    core.Now(),
	}
	if file != nil {
		// A new record per call: a copy, so an edit of the file does not
		// change a child that runs.
		def, err = d.define(ctx, child, file, modelName)
	}
	return child, def, append([]*core.Agent{}, agents...), err
}

// reusable reports whether a is the improvised subagent that want would
// create again: same name and parent, and still the model, sandbox and
// policy the parent has now. A name another parent made up is not shared.
func reusable(a, want *core.Agent) bool {
	return a.Labels["auto_kind"] == "subagent" && a.Labels["definition"] == "" &&
		a.Labels["parent"] == want.Labels["parent"] && a.SystemPrompt == "" &&
		a.Model == want.Model && a.Provider == want.Provider && a.Execution == want.Execution &&
		slices.Equal(a.Capabilities, want.Capabilities) && reflect.DeepEqual(a.Sandbox, want.Sandbox)
}

// childExecution derives a child's execution config from the parent's. A
// subagent carries no budget of its own (owner's rule), though it spends from
// the dollar budget of the turn that started it, if any: tokens, cost, turns
// and wall time are unlimited, so a large research task never dies mid-turn
// with "budget exceeded". It keeps the parent's mode, tool-output cap and
// approval policy; permission is set by the caller to the parent's mode.
func childExecution(p core.ExecutionConfig, input string) core.ExecutionConfig {
	return core.ExecutionConfig{
		Mode:           p.Mode,
		MaxRuntimeSec:  0, // unlimited
		MaxBudgetUSD:   0, // unlimited
		MaxTokens:      0, // unlimited
		MaxTurns:       0, // unlimited
		MaxToolOutput:  p.MaxToolOutput,
		ApprovalPolicy: p.ApprovalPolicy,
		PermissionMode: p.PermissionMode,
		Unlimited:      true,
	}
}

//go:noinline
func nowPtr() *time.Time { t := core.Now(); return &t }

// childProgress tallies a child run's events for the parent's stream: the
// session emits subagent.progress as the child works, and clients render
// the spawning call's row from those events alone.
type childProgress struct {
	mu       sync.Mutex
	toolUses int
	tokens   int64
}

// observe folds one child event in. It reports the fields of a
// subagent.progress event when the event is worth announcing (a tool call).
func (p *childProgress) observe(ev core.Event) (map[string]any, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, k := range []string{"used_tokens", "tokens"} {
		if n, ok := ev.Data[k].(int64); ok && n > p.tokens {
			p.tokens = n
		}
		if n, ok := ev.Data[k].(int); ok && int64(n) > p.tokens {
			p.tokens = int64(n)
		}
		if n, ok := ev.Data[k].(float64); ok && int64(n) > p.tokens {
			p.tokens = int64(n)
		}
	}
	if ev.Type != "tool.start" {
		return nil, false
	}
	p.toolUses++
	tool, _ := ev.Data["tool"].(string)
	command, _ := ev.Data["command"].(string)
	return map[string]any{
		"tool_uses": p.toolUses,
		"tokens":    p.tokens,
		"tool":      tool,
		"command":   command,
	}, true
}

// totals are the final counts for subagent.finished.
func (p *childProgress) totals() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return map[string]any{"tool_uses": p.toolUses, "tokens": p.tokens}
}

type childObserverKey struct{}

// withChildObserver makes a delegated run report each of its events to fn
// as well as to its own task's stream.
func withChildObserver(ctx context.Context, fn func(core.Event)) context.Context {
	return context.WithValue(ctx, childObserverKey{}, fn)
}

func childObserverFrom(ctx context.Context) func(core.Event) {
	fn, _ := ctx.Value(childObserverKey{}).(func(core.Event))
	return fn
}
