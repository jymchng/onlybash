package server

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/store"
)

// forkKey is task metadata: the session whose conversation a subagent of
// /subtask has a copy of.
const forkKey = "fork_of"

// forkName is the name of such a subagent, as Claude Code's Agent(fork).
const forkName = "fork"

// forkedSkillKey is task metadata: the skill with context: fork that a
// subagent runs.
const forkedSkillKey = runtime.ForkedSkillKey

// forkedAllowsKey is task metadata: the rules of that skill's allowed-tools,
// one a line.
const forkedAllowsKey = "skill_allows"

// forkedSkill puts a skill's own fields on the subagent that runs it.
func (d *delegator) forkedSkill(meta map[string]string, sk *skills.Skill) {
	meta[forkedSkillKey] = sk.Name
	if sk.Effort != "" && d.parent.Metadata[runtime.EffortFixedKey] != "true" {
		meta["effort"] = sk.Effort
	}
	if len(sk.AllowedTools) > 0 {
		meta[forkedAllowsKey] = strings.Join(sk.AllowedTools, "\n")
	}
	for _, r := range sk.DisallowedTools {
		if have := meta["disallowed_tools"]; have != "" {
			r = have + "\n" + r
		}
		meta["disallowed_tools"] = r
	}
}

// Subtask implements POST /v1/sessions/{id}/subtasks: a subagent with a copy
// of the conversation works on input, and its answer comes back as a task
// notification. It works beside a turn of the conversation, too.
func (e *Executor) Subtask(ctx context.Context, sessionID, input, description string, program bool) (*api.Subtask, error) {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return nil, err
	}
	last := clientTask(tasks)
	if last == nil {
		if program { // the turn of the copied conversation is not its own
			return nil, api.ErrNoConversation
		}
		if last, err = e.copiedTurn(ctx, sessionID); err != nil {
			return nil, err
		}
		tasks = append(tasks, last)
	}
	if last, _, _, err = standing(last, tasks); err != nil {
		return nil, err
	}
	// The newest turn is the parent; what the person's own last prompt was
	// sent with holds for it, as for a wake.
	parent := *tasks[len(tasks)-1]
	parent.Metadata, parent.Execution = last.Metadata, last.Execution
	d := e.delegatorFor(&parent, 0)
	child, failed := make(chan *core.Task, 1), make(chan error, 1)
	d.fork, d.program = true, program
	e.srv.shells.InBackground(ctx, sessionID, description, forkName, func(bg context.Context) (string, error) {
		answer, err := d.Delegate(runtime.WithDelegationOptions(bg, runtime.DelegationOptions{
			Description: description, Background: true, Isolation: "none", Started: func(t *core.Task) { child <- t },
		}), forkName, input)
		failed <- err
		return answer, err
	})
	select {
	case t := <-child:
		return &api.Subtask{TaskID: t.ID, ParentTaskID: parent.ID, AgentID: t.AgentID}, nil
	case err := <-failed:
		select {
		case t := <-child: // it was started, and has ended since
			return &api.Subtask{TaskID: t.ID, ParentTaskID: parent.ID, AgentID: t.AgentID}, nil
		default:
			return nil, err
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// forkAgent is a copy of the conversation's agent for one subtask, on the
// model the conversation runs on.
func (d *delegator) forkAgent(ctx context.Context) (*core.Agent, error) {
	parent, err := d.exec.srv.Store.GetAgent(ctx, d.parent.AgentID)
	if err != nil {
		return nil, errs.Errorf("resolve parent agent: %w", err)
	}
	child := *parent
	child.ID, child.Name, child.Version = core.NewID(core.PrefixAgent), forkName, 1
	child.CreatedAt, child.UpdatedAt = core.Now(), core.Now()
	child.Labels = map[string]string{"delegated": "true", "parent": parent.ID, "auto": "true", "auto_kind": "subagent"}
	if sess, err := d.exec.srv.Store.GetSession(ctx, d.parent.SessionID); err == nil {
		child.Model, child.Provider = effectiveModel(sess, parent)
	}
	if err := d.exec.srv.Store.CreateAgent(ctx, &child); err != nil {
		return nil, errs.Errorf("create child agent: %w", err)
	}
	return &child, nil
}

// forkDropped are the keys of the person's turn that its copy does not take
// over, beside wakeDropped: how a conversation starts and ends, and what only
// a main conversation is.
var forkDropped = []string{core.MetaWake, core.MetaSchedule, SessionStartKey, InteractiveKey, runtime.PipedInputKey, "no_session_persistence", "description", teammateKey}

// forkMetadata is what the conversation's turns are sent with: its flags,
// rules, folders and effort hold in the copy.
func forkMetadata(from *core.Task) map[string]string {
	meta := NextTurnMetadata(from)
	meta[forkKey] = from.SessionID
	if from.Metadata[InteractiveKey] == "true" {
		meta[forkRemindKey] = "true"
	}
	return meta
}

// NextTurnMetadata is what of a turn's settings holds for a turn after it:
// flags, rules, folders and effort, and nothing that was about its prompt.
func NextTurnMetadata(from *core.Task) map[string]string {
	meta := maps.Clone(from.Metadata)
	if meta == nil {
		meta = map[string]string{}
	}
	for _, k := range wakeDropped {
		delete(meta, k)
	}
	for _, k := range forkDropped {
		delete(meta, k)
	}
	return meta
}

// openFork gives a new copy its conversation, and says what it is a copy of.
func (e *Executor) openFork(ctx context.Context, task *core.Task, dir string) (*runtime.Fork, error) {
	from := task.Metadata[forkKey]
	if from == "" {
		return nil, nil
	}
	if _, err := e.srv.Store.GetSession(ctx, from); err != nil {
		return nil, errs.Errorf("the conversation to copy: %w", err)
	}
	state, err := e.workspace(&core.Session{ID: from})
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, "memory", "transcript.json")); os.IsNotExist(err) {
		if err := runtime.ForkTranscript(e.srv.transcripts, state, dir); err != nil {
			return nil, err
		}
	}
	return &runtime.Fork{SessionID: from, ControlSocket: e.srv.ctl.ensure(from), StateDir: state}, nil
}
