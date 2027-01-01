package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// forkSkillAgent runs a skill with context: fork that names no agent.
const forkSkillAgent = "general-purpose"

// ForkedSkillKey is task metadata: the skill with context: fork that a subagent
// runs.
const ForkedSkillKey = "skill"

// forkedIntro stands before the skill's text in the subagent's prompt.
const forkedIntro = "Do what the %q skill says (directory: %s). " + loadedNote + "Your last message is the result. Its instructions:\n\n"

// forksSkill reports whether a subagent gets the skill. A run that may start
// none (a deny rule, an agent's list of tools) reads it itself, and so does the
// subagent that was started for it: else it would hand the work on for ever.
func forksSkill(cfg *Config, tools *toolRegistry, sk skills.Skill) bool {
	return sk.Fork && tools.has("task") && ownSkill(cfg) != sk.Name
}

// ownSkill is the skill with context: fork that this subagent runs, or "".
func ownSkill(cfg *Config) string {
	if cfg.Task == nil {
		return ""
	}
	return cfg.Task.Metadata[ForkedSkillKey]
}

// forkedPrompt notes that the subagent's prompt has its skill, so that it stays
// after a summary. Later messages to the subagent do not have it.
func (cfg *Config) forkedPrompt(prompt string) string {
	sk, ok := skills.Find(cfg.Skills, ownSkill(cfg))
	if ok && strings.HasPrefix(prompt, fmt.Sprintf(forkedIntro, sk.Name, sk.Dir)) {
		cfg.loads(sk.Name, sk.Dir, prompt)
	}
	return prompt
}

// runForked gives a skill's text to a subagent, which sees nothing of the
// conversation. The answer is "" for one that works in the background: it
// arrives as a task notification.
func (e *EngineImpl) runForked(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry, sk skills.Skill, args string) (answer string, err error) {
	before := cfg.effort
	cfg.skillEffort(sk) // for ${CLAUDE_EFFORT}
	by := typedBy(cfg)
	if toolCallIDFrom(ctx) != "" {
		by = byModel
	}
	text, err := e.skillText(ctx, cfg, ws, tools, sk, args, by)
	cfg.effort = before
	if err != nil {
		return "", err
	}
	if cfg.SkillUsed != nil {
		cfg.SkillUsed(sk.Name)
	}
	input := skillPrompt(sk, forkedIntro, text)
	sk.AllowedTools = cfg.skillAllows(&sk) // for the subagent's calls
	agent := cmp.Or(sk.Agent, forkSkillAgent)
	started, failed := make(chan struct{}, 1), make(chan error, 1)
	opts := DelegationOptions{
		Description: skillCall(sk, args), ToolCallID: toolCallIDFrom(ctx), Skill: &sk,
		Background: !sk.Wait && cfg.Shells != nil && cfg.Session != nil && !awaitsAgents(cfg),
		Started:    func(*core.Task) { started <- struct{}{} },
	}
	ctx = WithDelegationOptions(ctx, opts)
	if opts.Background && !cfg.Shells.skillBegins(cfg.Session.ID, sk.Name) {
		// As in Claude Code: the turn waits for the second use of a skill whose
		// first one still works.
		opts.Background = false
		ctx = WithDelegationOptions(ctx, opts)
	}
	if !opts.Background {
		answer, err = e.delegator.Delegate(ctx, agent, input)
		return cmp.Or(answer, "(no answer)"), err
	}
	cfg.Shells.skillInBackground(ctx, cfg.Session.ID, opts.Description, agent, func(bg context.Context) (string, error) {
		defer cfg.Shells.skillEnds(cfg.Session.ID, sk.Name)
		answer, err := e.delegator.Delegate(bg, agent, input)
		failed <- err
		return answer, err
	})
	select {
	case <-started:
		return "", nil
	case err := <-failed:
		if len(started) > 0 {
			return "", nil // it has ended since
		}
		return "", err
	}
}

// skillInBackground is InBackground for a skill. Its notice says that the skill
// has run: one that only names an agent "/skill …" reads like a command still to
// be done, and the skill ran a second time.
func (r *Shells) skillInBackground(ctx context.Context, sessionID, call, agent string, run func(context.Context) (string, error)) {
	ended := r.named(sessionID, call, agent)
	r.inBackground(ctx, sessionID, func(ctx context.Context) (string, error) {
		defer ended()
		return run(ctx)
	}, func(answer string, err error) {
		notice := agentNotice(call, agent, answer, err)
		if err == nil {
			capped, _ := agentReport(answer)
			notice = fmt.Sprintf("The skill %q has run, in a subagent of its own (%s): do not run it again for this. Its answer, which the user has not seen yet:\n%s", call, agent, capped)
		}
		r.agentEnded(sessionID, notice, agentRow(call, agent, err))
	})
}

// skillBegins reports whether no subagent of the session works on the skill
// in the background; then one does, until skillEnds.
func (r *Shells) skillBegins(sessionID, name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := [2]string{sessionID, name}
	if r.skillForks[key] {
		return false
	}
	if r.skillForks == nil {
		r.skillForks = map[[2]string]bool{}
	}
	r.skillForks[key] = true
	return true
}

func (r *Shells) skillEnds(sessionID, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.skillForks, [2]string{sessionID, name})
}

// skillCall is a skill's use as a person types it, on one short line.
func skillCall(sk skills.Skill, args string) string {
	line := []rune(strings.Join(strings.Fields("/"+sk.Name+" "+args), " "))
	if len(line) > 60 {
		line = append(line[:59], '…')
	}
	return string(line)
}

// skillInFork is the skill tool's call of a skill with context: fork. It asks
// the rules about the subagent as the task tool would.
func (e *EngineImpl) skillInFork(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry, sk skills.Skill, args string) toolResult {
	agent := cmp.Or(sk.Agent, forkSkillAgent)
	call, _ := json.Marshal(map[string]string{"agent_id": agent, "description": skillCall(sk, args)})
	if _, r := e.permitCall(context.WithValue(ctx, hookedCallKey{}, hookedCall{}), cfg, model.ToolCall{Name: "task", Arguments: string(call)}); r != nil {
		return *r
	}
	if r := e.permitAgent(ctx, cfg, agent, "The skill "+strings.TrimSpace("/"+sk.Name+" "+args)); r != nil {
		return *r
	}
	answer, err := e.runForked(ctx, cfg, ws, tools, sk, args)
	if err != nil {
		return errorResult("%v", err)
	}
	res := newResult()
	res.Data["name"], res.Data["agent_id"] = sk.Name, agent
	if answer == "" {
		res.Data["status"] = "dispatched"
		res.Data["note"] = "This skill runs in a subagent of its own. Its answer arrives as a task notification; do not do its work yourself."
		return res
	}
	res.Data["status"] = "completed"
	capped, dropped := agentReport(answer)
	res.Data["answer"] = capped
	if dropped > 0 {
		res.Data["truncated_bytes"] = dropped
	}
	return res
}

// typedFork runs a skill with context: fork that a person typed. The turn
// needs no model: it ends with the subagent's answer, or with the word that
// it works.
func (e *EngineImpl) typedFork(ctx context.Context, cfg *Config, st *runState, sk skills.Skill, args string) (string, error) {
	answer, err := e.runForked(ctx, cfg, st.ws, st.tools, sk, args)
	if err != nil {
		return "", errs.Errorf("/%s: %w", sk.Name, err)
	}
	return cmp.Or(answer, fmt.Sprintf("The skill /%s runs in a subagent (%s). Its answer comes back here.", sk.Name, cmp.Or(sk.Agent, forkSkillAgent))), nil
}
