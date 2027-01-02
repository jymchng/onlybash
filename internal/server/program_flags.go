package server

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// A program of an agent may give any flags to a conversation that it begins. In
// another one its prompt allows nothing that is not allowed there, as a message
// from send_message does not: what its flags take away counts, the rest does not.

// programsKeys are the metadata keys that count from it: they take something
// away, or say what the prompt is and how its answer is wanted. All others are
// left out, those too that nobody has thought of here.
var programsKeys = []string{
	"disallowed_tools", "tools", "strict_mcp_config", "disable_skills", RequireHooksKey, NoSpendingKey, "no_session_persistence", core.MetaMentionsOff,
	"effort", effortOwnKey, runtime.EffortFixedKey, "thinking", betasKey, "json_schema", runtime.MovedSectionsKey, "await_background_agents", runtime.WaitCeilingKey, runtime.OnePromptKey, runtime.PipedInputKey,
	runtime.WorkflowKeywordKey, runtime.UltracodeKey, core.MetaMessageID, core.MetaDescribe, core.MetaAside, core.MetaEndUnread, core.MetaPromptHost,
	core.MetaNamedFiles, core.MetaFileMentions, core.MetaPastedImages, InteractiveKey, NoApprovalQueueKey, runtime.UnattendedKey,
	core.MetaTitle, runtime.PlanBesideKey, runtime.PlanAskedKey, SessionStartKey, hookEventsKey, noPromptKey, "description", core.MetaFromProgram, core.MetaProgramOf, core.MetaSpeaksAtMost, metaModeCeiling,
}

// placeKeys say where a turn works. They stay as they are in the conversation.
var placeKeys = []string{ProjectDirKey, SettingsDirKey, sandboxDirsKey, "worktree", "worktree_branch", worktreeFromKey}

// silentKeys go without a word: a client sends them by itself.
var silentKeys = append([]string{runtime.SkipCriticalRmKey, runtime.SkipMountedRmKey, runtime.DontAskPlanKey, core.MetaMainAgent, "goal_flow_headless"}, placeKeys...)

// wholeFlags take away so much that a turn without them is not what was asked
// for, and cannot hold for one turn of another's conversation.
var wholeFlags = []string{runtime.RestrictedKey, "bare", safeModeKey, "setting_sources"}

// askersKeys say who asked for a turn and who gets its answer. The daemon sets
// them; of a program they do not count in any conversation.
var askersKeys = []string{"message_from", SpawnedBySessionKey, core.MetaSpawnedByHost, SpawnedByTaskKey, SpawnedByToolCallKey, readsMessagesKey,
	metaAMPReplyMachine, metaAMPReplySession, metaAMPReplyAgent, metaAMPCorrelation, metaAMPDelivery}

// programOf is the conversation whose command started the program that sent the
// request, "" when that is not known.
func (e *Executor) programOf(r *http.Request) string {
	id, _ := conversationPath(r.Context(), e.srv.Store, programSession(r), nil)
	return id
}

// programFlags takes from t, a program's prompt for a conversation that it did
// not begin, what would allow more than is allowed there, and returns the names
// of what it left out. What the conversation does without holds for t as well.
func (e *Executor) programFlags(ctx context.Context, t *core.Task, sessionID string) (left []string, err error) {
	md, was := t.Metadata, maps.Clone(t.Metadata)
	now, err := e.presentFlags(ctx, sessionID)
	if err != nil {
		return nil, errs.Errorf("it could not be read what the conversation may do: %w", err)
	}
	for _, k := range wholeFlags {
		if md[k] != "" && md[k] != now[k] {
			return nil, errs.Errorf("%s does not count in a conversation that this agent's commands did not begin, and without it the turn would run with more than you asked for. Send the prompt without it, or begin a conversation of your own with it", flagName(k))
		}
	}
	for k, v := range md {
		switch {
		case slices.Contains(programsKeys, k) || slices.Contains(wholeFlags, k) || k == promptsKey && v == "none":
			continue
		case k == flagKey:
			tight, loose, err := config.WhatTightens(v)
			if err != nil {
				return nil, err
			}
			for _, name := range loose {
				left = append(left, "--settings "+name)
			}
			if md[k] = tight; tight != "" {
				continue
			}
		case !slices.Contains(silentKeys, k):
			left = append(left, flagName(k))
		}
		delete(md, k)
	}
	slices.Sort(left)
	md[core.MetaSkillsGrantNothing] = "true"
	if err := stricter(md, now); err != nil {
		return nil, err
	}
	last, err := e.staysThere(ctx, md, was, sessionID)
	if err != nil {
		return nil, err
	}
	policies := []string{core.ApprovalNever, core.ApprovalSensitive, core.ApprovalAlways}
	if p := last.Execution.ApprovalPolicy; slices.Index(policies, t.Execution.ApprovalPolicy) < slices.Index(policies, p) {
		t.Execution.ApprovalPolicy = p
		left = append(left, "approval_policy")
	}
	return left, nil
}

// staysThere puts the folder in which a conversation works last into md, and the
// one that was given only where no turn has had any. It returns the turn it found.
func (e *Executor) staysThere(ctx context.Context, md, given map[string]string, sessionID string) (*core.Task, error) {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return nil, errs.Errorf("it could not be read where the conversation works: %w", err)
	}
	last, from := &core.Task{}, given
	for _, t := range slices.Backward(tasks) {
		if t.Metadata[ProjectDirKey] != "" {
			last, from = t, t.Metadata
			break
		}
	}
	for _, k := range placeKeys {
		if from[k] != "" {
			md[k] = from[k]
		}
	}
	return last, nil
}

// flagName is the flag of a metadata key, or the key.
func flagName(key string) string {
	switch key {
	case "permission_prompt_tool":
		return "--permission-prompt-tool"
	case runtime.SubagentPromptKey:
		return "--append-subagent-system-prompt"
	case fallbackModelKey:
		return "--fallback-model"
	}
	for _, f := range newFlags {
		if f[0] == key {
			return f[1]
		}
	}
	return key
}
