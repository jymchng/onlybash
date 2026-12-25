package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/workflow/saved"
	"github.com/jymchng/onlybash/internal/workflow/script"
)

// The workflow tool (PRD-081): a JavaScript script starts agents and combines
// their answers, beside the conversation.

const workflowToolName = "workflow"

// ActionWorkflow marks the question before a workflow starts. The script is in
// it as it is, so a client keeps every space and shows all of it.
const ActionWorkflow = "workflow"

const workflowDescription = "Run a workflow: a JavaScript script that starts many subagents and combines their answers. It runs in the background; its result arrives as a task notification. " +
	"Use it only when the user asks for a workflow, or names one that is saved; a few subagents are the task tool's work.\n" +
	"- Give name for a saved workflow, or script for one that you write. The user is shown the script and decides.\n" +
	"- A script begins with `export const meta = { name: '…', description: '…' }` (plain values only; phases: [{title}] if it has some). The rest is plain JavaScript with top-level await and return.\n" +
	"- agent(prompt, {label, schema, model, agentType, isolation}) starts one subagent, which sees only its prompt. It gives its answer as text, or with a JSON Schema of type object as an object; null when it was stopped or its model failed. isolation: 'worktree' when agents change the same files.\n" +
	"- pipeline(list, fn) runs fn for each item and parallel([() => agent(…), …]) runs functions, at the same time; what fails becomes null, so filter(Boolean).\n" +
	"- phase(title) groups the agents that follow, log(text) tells the user something, args is the input.\n" +
	"- There are no files, commands, network, imports, Date.now() or Math.random(): agents do that work. At most 1000 agents."

type workflowArgs struct {
	Name            string          `json:"name,omitempty"`
	Script          string          `json:"script,omitempty"`
	Args            json.RawMessage `json:"args,omitempty"`
	Title           string          `json:"title,omitempty"`
	Description     string          `json:"description,omitempty"`
	ScriptPath      string          `json:"scriptPath,omitempty"`
	ResumeFromRunID string          `json:"resumeFromRunId,omitempty"`
}

// offersWorkflows: the conversation has the tool. Its forks see it too, for
// the same request as their parent's, which the provider has cached.
func (e *EngineImpl) offersWorkflows(cfg *Config) bool {
	return e.delegator != nil && cfg.Shells != nil && cfg.Session != nil && cfg.Task != nil && !cfg.NoWorkflows &&
		(cfg.Task.ParentTaskID == "" || cfg.Fork != nil)
}

// startsWorkflows: only the conversation itself starts them, not its agents.
func (e *EngineImpl) startsWorkflows(cfg *Config) bool {
	return e.offersWorkflows(cfg) && cfg.Task.ParentTaskID == ""
}

func (e *EngineImpl) workflowTool(cfg *Config) tool {
	object := map[string]any{"type": "object", "additionalProperties": true}
	scalars := []any{map[string]any{"type": "string"}, map[string]any{"type": "number"}, map[string]any{"type": "boolean"}}
	var b strings.Builder
	b.WriteString(workflowDescription)
	if len(cfg.Workflows) > 0 {
		b.WriteString("\n\nSaved workflows:\n")
	}
	for i, w := range cfg.Workflows {
		if b.Len() > maxSkillListing {
			fmt.Fprintf(&b, "- … %d more\n", len(cfg.Workflows)-i)
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", w.Name, truncateRunes(strings.Join(strings.Fields(w.Description), " "), 500))
	}
	return tool{
		schema: model.ToolSchema{
			Name:        workflowToolName,
			Description: strings.TrimRight(b.String(), "\n"),
			Parameters: objectSchema(map[string]any{
				"name":   stringSchema("A saved workflow, as listed."),
				"script": stringSchema("The script of a workflow that you write."),
				"args": map[string]any{
					"description": "The input: any JSON value, which the script reads as args.",
					"anyOf": append([]any{object, map[string]any{"type": "array", "items": map[string]any{"anyOf": append([]any{object}, scalars...)}}},
						scalars...),
				},
			}),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var a workflowArgs
			if err := decodeArgs(raw, &a); err != nil {
				return errorResult("%v", err)
			}
			var w saved.Workflow
			switch {
			case !e.startsWorkflows(cfg):
				return errorResult("a subagent cannot start a workflow: say in your answer that one is needed")
			case a.ScriptPath != "" || a.ResumeFromRunID != "":
				return errorResult("scriptPath and resumeFromRunId are not supported yet: give name or script")
			case (a.Name == "") == (a.Script == ""):
				return errorResult("give either name or script")
			case a.Name != "":
				var ok bool
				if w, ok = saved.Find(cfg.Workflows, a.Name); !ok {
					return errorResult("there is no saved workflow %q", a.Name)
				}
			default:
				var err error
				if w, err = saved.Parse(a.Script); err != nil {
					return errorResult("the script cannot run: %v", err)
				}
			}
			return e.startWorkflow(ctx, cfg, w, a.Args)
		},
	}
}

// startWorkflow asks where it has to, and starts w.
func (e *EngineImpl) startWorkflow(ctx context.Context, cfg *Config, w saved.Workflow, args json.RawMessage) toolResult {
	if string(args) == "null" {
		args = nil
	}
	if r := e.permitWorkflow(ctx, cfg, w, args); r != nil {
		r.refused = true
		e.endRefusedTurn(cfg, r)
		return *r
	}
	if ctx.Err() != nil {
		return errorResult("the turn was stopped; the workflow did not start")
	}
	sid := cfg.Session.ID
	started := time.Now()
	run := &scriptRun{
		workflow: w, args: args, from: context.WithoutCancel(ctx), callID: toolCallIDFrom(ctx),
		delegate: e.delegator.Delegate, over: cfg.scriptBudget,
		info: ScriptInfo{Name: w.Name, File: w.File, Phases: w.Phases},
	}
	run.ended = func(s *scriptRun, err error) {
		if errors.As(err, new(LeftError)) {
			cfg.Shells.AgentGone(sid) // who left hears of it with the conversation
			return
		}
		text, row := scriptNotice(s, err, time.Since(started))
		cfg.Shells.agentEnded(sid, text, row)
	}
	cfg.Shells.AgentStarted(sid)
	sh := cfg.Shells.startWatched(sid, cfg.Task.ID, run.callID, "Workflow "+w.Name, run,
		sandbox.ExecRequest{Command: "workflow " + w.Name}, true, nil, "", 0)
	if ctx.Err() != nil {
		cfg.Shells.Kill(sh.info.ID) // who stopped the turn may have looked for it before
	}
	return toolResult{Data: map[string]any{
		"status": "started", "workflow": w.Name, "shell_id": sh.info.ID,
		"message": "It runs in the background. Its result arrives as a task notification: do not wait for it or repeat its work. shell_output reads its log, kill_shell stops it.",
	}}
}

// LeftError ends the workflows of a conversation that its last terminal left.
type LeftError struct{}

func (LeftError) Error() string {
	return "the conversation was left while it ran; /background keeps one running"
}

// scriptNotice is what the model and the person hear of the end of s.
func scriptNotice(s *scriptRun, err error, took time.Duration) (string, core.Notice) {
	info := s.snapshot(true)
	name := fmt.Sprintf("Workflow %q", info.Name)
	n := len(info.Agents)
	about := fmt.Sprintf("%d %s, %s", n, pluralWord(n, "agent", "agents"), took.Round(time.Second))
	switch {
	case errors.Is(err, context.Canceled):
		return name + " was stopped by the user (" + about + ").", core.Notice{Text: name + " was stopped", State: "stopped"}
	case errors.As(err, new(LeftError)):
		return name + " was stopped (" + about + "): " + err.Error(), core.Notice{Text: name + " was stopped: " + err.Error(), State: "stopped"}
	case err != nil:
		return fmt.Sprintf("%s failed (%s): %v", name, about, err), core.Notice{Text: name + " failed: " + truncateRunes(err.Error(), 200), State: "failed"}
	}
	result, omitted := truncateOutput(info.Result, maxDelegationBytes, "result")
	if omitted > 0 {
		result += "\n(shell_output reads all of it)"
	}
	return fmt.Sprintf("%s finished (%s). Its result:\n%s", name, about, result), core.Notice{Text: name + " finished", State: "completed"}
}

// permitWorkflow decides whether w may start: nil, or what the model hears.
//
// As in Claude Code auto mode asks before the first workflow only, manual and
// acceptEdits before each unless the person said not to ask again, and bypass
// never. A repository's file differs: whatever the mode, the person has to
// have seen and allowed its very content.
func (e *EngineImpl) permitWorkflow(ctx context.Context, cfg *Config, w saved.Workflow, args json.RawMessage) *toolResult {
	refuse := func(format string, a ...any) *toolResult {
		r := errorResult(format, a...)
		return &r
	}
	hc, _ := ctx.Value(hookedCallKey{}).(hookedCall)
	mode := effectiveMode(cfg)
	theirs := w.Project != "" && !w.Approved(cfg.WorkflowsIn)
	ruled := hc.decision == hooks.Ask
	allowed := cfg.Rules.allowsWorkflow(w.Name) || hc.decision == hooks.Allow && mode != core.PermPlan
	detail := workflowDetail(w, args)
	if w.Changed(cfg.WorkflowsIn) {
		detail = "THIS FILE CHANGED since you allowed it.\n" + detail
	}
	ask := permissionPrompt(cfg)
	switch {
	case theirs:
	case mode == core.PermBypass && (!ruled || hc.asked == ""):
		return nil
	case ruled:
	case allowed && mode != core.PermAuto, w.Approved(cfg.WorkflowsIn) && mode != core.PermAuto:
		return nil
	case mode == core.PermAuto && (allowed || ask == nil || saved.AutoAllowed() || w.Approved(cfg.WorkflowsIn)):
		return e.autoJudge(ctx, cfg, permCall, workflowToolName, detail, false)
	}
	if mode == core.PermDontAsk {
		return refuse("Starting a workflow needs permission and the session is in dontAsk mode, so it was refused. %sAn allow rule Workflow(%s) in the settings can permit it; tell the user what you needed.", hc.asked, w.Name)
	}
	if !theirs {
		if r, done := e.permissionHook(ctx, cfg, ruled); done {
			return r
		}
		if name := promptToolName(cfg); name != "" {
			return e.askPromptTool(ctx, cfg, name, permCall, workflowToolName, detail)
		}
	}
	if ask == nil {
		switch {
		case theirs:
			return refuse("The workflow %s comes with the repository (%s) and the user has not allowed its content. Nobody can be asked here: they start it once in an interactive session and choose not to be asked again. Report that; do not run its steps another way.", w.Name, w.File)
		case cfg.Approvals != nil:
			if err := e.gate(ctx, cfg, workflowToolName, detail); err != nil {
				return refuse("action denied: %v. You may choose a different approach.", err)
			}
			return nil
		}
		return refuse("Starting a workflow needs the user's permission (%s mode), and nobody can be asked here. %sAn allow rule Workflow(%s) in the settings can permit it. Report what you need to do instead of doing it.", modeWord(mode), hc.asked, w.Name)
	}
	q := core.Question{Kind: core.QuestionPermission, Header: "Run a workflow", Action: ActionWorkflow, Question: detail,
		Options: []core.QuestionOption{{Label: "Yes, run it"}}}
	again := ""
	if w.File != "" && cfg.WorkflowsIn != "" && !ruled {
		again = "Yes, and don't ask again for " + w.Name + " in " + cfg.WorkflowsIn
		o := core.QuestionOption{Label: again}
		if w.Project != "" {
			o.Description = "asks again when the file changes"
		}
		q.Options = append(q.Options, o)
	}
	q.Options = append(q.Options, core.QuestionOption{Label: "No, and tell OnlyBash what to do differently (esc)"})
	answer, comment, err := askPermission(ctx, ask, q)
	switch {
	case errors.Is(err, ErrDeclined):
		return stopResult()
	case err != nil:
		return refuse("permission prompt failed: %v", err)
	case answer == again && again != "":
		if err := w.Approve(cfg.WorkflowsIn); err != nil {
			slog.Warn("keep the approval of a workflow", "name", w.Name, "err", err)
		}
	case answer != q.Options[0].Label:
		return declineResult(answer, comment)
	}
	if mode == core.PermAuto && !saved.AutoAllowed() {
		if err := saved.AllowAuto(); err != nil {
			slog.Warn("keep the approval of workflows in auto mode", "err", err)
		}
	}
	return nil
}

// workflowDetail is what the person decides about: all of it.
func workflowDetail(w saved.Workflow, args json.RawMessage) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", w.Name, w.Description)
	switch {
	case w.Project != "":
		fmt.Fprintf(&b, "From this repository: %s\n", w.File)
	case w.File != "":
		fmt.Fprintf(&b, "From %s\n", w.File)
	default:
		b.WriteString("Written by the model for this task\n")
	}
	if len(w.Phases) > 0 {
		b.WriteString("Phases:")
		for i, p := range w.Phases {
			fmt.Fprintf(&b, " %d. %s", i+1, p.Title)
		}
		b.WriteString("\n")
	}
	if len(args) > 0 {
		fmt.Fprintf(&b, "Input: %s\n", args)
	}
	fmt.Fprintf(&b, "It can start up to %d agents, %d at a time. Each works in this conversation's permission mode, or a stricter one.\n\n%s", script.MaxAgents, agentsAtOnce(), strings.TrimRight(w.Source, "\n"))
	return b.String()
}

// allowsWorkflow reports whether an allow rule names the workflow: Workflow or
// Workflow(name).
func (r *PermissionRules) allowsWorkflow(name string) bool {
	if r == nil {
		return false
	}
	for _, rule := range r.allows() {
		if callMatches(rule, workflowToolName, name, nil) {
			return true
		}
	}
	return false
}

// scriptBudget counts what a workflow's agents used against the limits of the
// turn that started it, or else of its conversation. The turn may be over.
func (cfg *Config) scriptBudget(usd float64, tokens int64) error {
	if cfg.meter == nil {
		return nil
	}
	return cfg.meter.addScript(usd, tokens)
}

func (m *BudgetMeter) addScript(usd float64, tokens int64) error {
	m.mu.Lock()
	m.scriptCost += usd
	m.scriptTokens += tokens
	all := m.used.Total() + m.scriptTokens
	m.mu.Unlock()
	used, limit := m.budget()
	if m.session != nil && m.session.Total != nil {
		used = max(used, m.session.Total())
	}
	switch {
	case m.exec.MaxTokens > 0 && all >= m.exec.MaxTokens:
		return errs.Errorf("%w: tokens %d/%d", ErrBudgetExceeded, all, m.exec.MaxTokens)
	case limit > 0 && used >= limit && m.session != nil:
		return errs.Errorf("%w: %s", ErrBudgetExceeded, sessionSpent(used, limit))
	case limit > 0 && used >= limit:
		return errs.Errorf("%w: cost $%.4f/$%.4f", ErrBudgetExceeded, used, limit)
	case m.exec.MaxRuntimeSec > 0 && time.Since(m.startedAt) >= time.Duration(m.exec.MaxRuntimeSec)*time.Second:
		return errs.Errorf("%w: runtime %ds", ErrBudgetExceeded, m.exec.MaxRuntimeSec)
	}
	return nil
}

// typedWorkflow starts the workflow that the prompt "/name input" names, and
// returns what the model is told of it.
func (e *EngineImpl) typedWorkflow(ctx context.Context, cfg *Config, name, input string) (string, error) {
	w, ok := saved.Find(cfg.Workflows, name)
	if !ok || !e.startsWorkflows(cfg) {
		return "", errs.Errorf("the workflow cannot run here")
	}
	var args json.RawMessage
	if input = strings.TrimSpace(input); input != "" {
		if args = json.RawMessage(input); !json.Valid(args) {
			args, _ = json.Marshal(input)
		}
	}
	r := e.startWorkflow(ctx, cfg, w, args)
	if r.stop {
		return "", errs.Errorf("you said no, so it did not start")
	}
	if text, failed := r.Data["error"].(string); failed {
		return "", errors.New(text)
	}
	b, _ := json.Marshal(r.Data)
	return fmt.Sprintf("The user started the saved workflow %q (%s) with /%s. %s\n\nTell the user in one sentence that it runs; do nothing else for it now.", w.Name, w.Description, w.Name, b), nil
}
