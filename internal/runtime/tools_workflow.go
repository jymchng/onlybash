package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/skills"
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
	"- phase(title) groups the agents that follow: call it before those of each phase in meta, also the first. log(text) tells the user something, args is the input.\n" +
	"- There are no files, commands, network, imports, Date.now() or Math.random(): agents do that work. At most 1000 agents."

// workflowSizes are the guidelines of workflowSizeGuideline, as Claude Code's.
var workflowSizes = map[string]int{"small": 5, "medium": 10, "large": 50}

const (
	// WorkflowKeywordKey ("true") marks the task of a typed prompt with the word
	// ultracode in it, and UltracodeKey those of a conversation in which the
	// model plans workflows without being asked.
	WorkflowKeywordKey = "workflow_keyword"
	UltracodeKey       = "ultracode"

	keywordNote = "\n\n<system-reminder>\nThe user wrote the keyword ultracode: they ask for a workflow. Write a script for this task and start it with the workflow tool, instead of working through the task turn by turn.\n</system-reminder>"

	ultracodeOn  = "Ultracode is on: the user wants workflows without asking for each. For every larger task plan one and start it with the workflow tool; several in a row are fine, such as one to understand, one to change and one to verify. Answer questions and do small tasks yourself."
	ultracodeOff = "Ultracode is off now: start a workflow only when the user asks for one."
)

func (e *EngineImpl) ultracode(cfg *Config) bool {
	return e.startsWorkflows(cfg) && taskFlag(cfg, UltracodeKey)
}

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

func (e *EngineImpl) workflowTool(cfg *Config, ws *Workspace) tool {
	object := map[string]any{"type": "object", "additionalProperties": true}
	scalars := []any{map[string]any{"type": "string"}, map[string]any{"type": "number"}, map[string]any{"type": "boolean"}}
	var b strings.Builder
	b.WriteString(workflowDescription)
	if n := workflowSizes[cfg.WorkflowSize]; n > 0 {
		fmt.Fprintf(&b, "\n- The user wants workflows of fewer than %d agents, unless they ask for more.", n)
	}
	// As in Claude Code only the person starts /deep-research.
	listed := slices.DeleteFunc(slices.Clone(cfg.Workflows), func(w saved.Workflow) bool { return w.Bundled })
	if len(listed) > 0 {
		b.WriteString("\n\nSaved workflows:\n")
	}
	for i, w := range listed {
		if b.Len() > skills.MaxListing {
			fmt.Fprintf(&b, "- … %d more\n", len(listed)-i)
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", w.Name, truncateRunes(strings.Join(strings.Fields(w.Description), " "), 500))
	}
	return tool{
		schema: model.ToolSchema{
			Name:        workflowToolName,
			Description: strings.TrimRight(b.String(), "\n"),
			Parameters: objectSchema(map[string]any{
				"name":            stringSchema("A saved workflow, as listed."),
				"script":          stringSchema("The script of a workflow that you write."),
				"scriptPath":      stringSchema("A file with the script, such as script_path of an earlier run or an edited copy of it. Goes before script and name."),
				"resumeFromRunId": stringSchema("The run_id of an earlier run in this conversation: agents that finished in it are not asked again, up to the first call that differs. Give its script too."),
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
			case a.ScriptPath != "":
				var refused *toolResult
				if w, refused = e.workflowIn(ctx, cfg, ws, a.ScriptPath); refused != nil {
					return *refused
				}
			case (a.Name == "") == (a.Script == ""):
				return errorResult("give one of name, script and scriptPath")
			case a.Name != "":
				var ok bool
				if w, ok = saved.Find(cfg.Workflows, a.Name); !ok {
					return errorResult("there is no saved workflow %q", a.Name)
				}
				if w.Bundled && a.ResumeFromRunID == "" {
					return errorResult("only the user starts %s, by typing /%s and the question", w.Name, w.Name)
				}
			default:
				var err error
				if w, err = saved.Parse(a.Script); err != nil {
					return errorResult("the script cannot run: %v", err)
				}
			}
			return e.startWorkflow(ctx, cfg, ws, w, a.Args, a.ResumeFromRunID)
		},
	}
}

// workflowIn reads the script in a file that the agent may read. One from the
// folder of an earlier run is the model's; any other counts as the
// repository's, unless it is a saved one of the person.
func (e *EngineImpl) workflowIn(ctx context.Context, cfg *Config, ws *Workspace, path string) (saved.Workflow, *toolResult) {
	fail := func(format string, a ...any) (saved.Workflow, *toolResult) {
		r := errorResult(format, a...)
		return saved.Workflow{}, &r
	}
	for _, w := range cfg.Workflows {
		if w.File == path {
			return w, nil
		}
	}
	data, refused := e.openForRead(ctx, cfg, ws, "read", path, script.MaxScript)
	if refused != nil {
		return saved.Workflow{}, refused
	}
	w, err := saved.Parse(string(data))
	if err != nil {
		return fail("the script in %s cannot run: %v", path, err)
	}
	if _, ours := insideReadOnlyRoot(toolOutputDir(ws), path); !ours {
		if !filepath.IsAbs(path) {
			path = filepath.Join(ws.Root, path)
		}
		w.File, w.Project = filepath.Clean(path), ws.Root
	}
	return w, nil
}

// startWorkflow asks where it has to, and starts w; resume names the run that
// it goes on from.
func (e *EngineImpl) startWorkflow(ctx context.Context, cfg *Config, ws *Workspace, w saved.Workflow, args json.RawMessage, resume string) toolResult {
	if string(args) == "null" {
		args = nil
	}
	var before []script.Answer
	if resume != "" {
		if cfg.Shells.runs(cfg.Session.ID, resume) {
			return errorResult("the run %s still goes on: stop it first with kill_shell", resume)
		}
		var err error
		if before, err = answersOf(toolOutputDir(ws), resume); err != nil {
			return errorResult("%v", err)
		}
	}
	if r := e.permitWorkflow(ctx, cfg, w, args, len(before)); r != nil {
		r.refused = true
		e.endRefusedTurn(cfg, r)
		return *r
	}
	if ctx.Err() != nil {
		return errorResult("the turn was stopped; the workflow did not start")
	}
	run, id := e.launchWorkflow(context.WithoutCancel(ctx), cfg, toolOutputDir(ws), w, args, before)
	if ctx.Err() != nil {
		cfg.Shells.Kill(id) // who stopped the turn may have looked for it before
	}
	data := map[string]any{
		"status": "started", "workflow": w.Name, "shell_id": id, "run_id": run.info.RunID,
		"message": "It runs in the background. Its result arrives as a task notification: do not wait for it or repeat its work. shell_output reads its log, kill_shell stops it.",
	}
	if run.info.Script != "" {
		data["script_path"] = run.info.Script
	}
	return toolResult{Data: data}
}

// launchWorkflow starts a run of w, which goes on from the answers before.
func (e *EngineImpl) launchWorkflow(ctx context.Context, cfg *Config, outputs string, w saved.Workflow, args json.RawMessage, before []script.Answer) (*scriptRun, string) {
	sid := cfg.Session.ID
	started := time.Now()
	run := &scriptRun{
		workflow: w, args: args, from: ctx, callID: toolCallIDFrom(ctx), before: before,
		delegate: e.delegator.Delegate, over: cfg.scriptBudget,
		info: ScriptInfo{RunID: core.NewID(runPrefix), Name: w.Name, File: w.File, Phases: w.Phases},
	}
	if !taskFlag(cfg, UltracodeKey) {
		run.many = cmp.Or(workflowSizes[cfg.WorkflowSize], manyAgents)
	}
	if outputs != "" {
		run.info.Script = run.kept.keepIn(filepath.Join(outputs, run.info.RunID), w.Source)
	}
	for i, to := range []*string{&run.save.Project, &run.save.User} {
		if dir := cfg.SaveWorkflowsIn[i]; dir != "" {
			*to = filepath.Join(dir, w.FileName())
		}
	}
	run.again = func() string {
		_, id := e.launchWorkflow(ctx, cfg, outputs, w, args, run.kept.all())
		return id
	}
	run.ended = func(s *scriptRun, err error) {
		if errors.As(err, new(LeftError)) || errors.As(err, new(PausedError)) {
			cfg.Shells.AgentGone(sid) // who left hears of it with the conversation, who paused knows it
			return
		}
		text, row := scriptNotice(s, err, time.Since(started))
		cfg.Shells.agentEnded(sid, text, row)
	}
	cfg.Shells.AgentStarted(sid)
	sh := cfg.Shells.startWatched(sid, cfg.Task.ID, run.callID, "Workflow "+w.Name, run,
		sandbox.ExecRequest{Command: "workflow " + w.Name}, true, nil, "", 0)
	return run, sh.info.ID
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
	bad := 0
	for _, a := range info.Agents {
		if a.State == ShellFailed {
			bad++
		}
	}
	if bad > 0 {
		about = fmt.Sprintf("%d %s, %d of them failed, %s", n, pluralWord(n, "agent", "agents"), bad, took.Round(time.Second))
	}
	goOn := ""
	if info.Script != "" {
		goOn = fmt.Sprintf(" If the user wants it to go on, call workflow with scriptPath %q and resumeFromRunId %q.", info.Script, info.RunID)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return name + " was stopped by the user (" + about + ")." + goOn, core.Notice{Text: name + " was stopped", State: "stopped"}
	case errors.As(err, new(LeftError)):
		return name + " was stopped (" + about + "): " + err.Error() + "." + goOn, core.Notice{Text: name + " was stopped: " + err.Error(), State: "stopped"}
	case err != nil:
		return fmt.Sprintf("%s failed (%s): %v.%s", name, about, err, goOn), core.Notice{Text: name + " failed: " + truncateRunes(err.Error(), 200), State: "failed"}
	}
	result, omitted := truncateOutput(info.Result, maxDelegationBytes, "result")
	if omitted > 0 {
		result += "\n(shell_output reads all of it)"
	}
	if _, ok := s.workflow.Research(nil); ok {
		result += "\n\n<system-reminder>\nIn your answer keep the numbers and addresses of the sources, and say what the report names as not answered or not confirmed. " +
			"Give nothing as a finding of the report that is not in it.\n</system-reminder>"
	}
	if bad > 0 {
		result += "\n\nThe script got null for each agent that failed: say so where it matters. Going on asks only these and what follows them again." + goOn
	}
	return fmt.Sprintf("%s finished (%s). Its result:\n%s", name, about, result), core.Notice{Text: name + " finished", State: "completed"}
}

// permitWorkflow decides whether w may start: nil, or what the model hears.
//
// As in Claude Code auto mode asks before the first workflow only, manual and
// acceptEdits before each unless the person said not to ask again, and bypass
// never. A repository's file differs: whatever the mode, the person has to
// have seen and allowed its very content.
func (e *EngineImpl) permitWorkflow(ctx context.Context, cfg *Config, w saved.Workflow, args json.RawMessage, before int) *toolResult {
	refuse := func(format string, a ...any) *toolResult {
		r := errorResult(format, a...)
		return &r
	}
	hc, _ := ctx.Value(hookedCallKey{}).(hookedCall)
	mode := effectiveMode(cfg)
	theirs := w.Project != "" && !w.Approved(cfg.WorkflowsIn)
	ruled := hc.decision == hooks.Ask
	allowed := cfg.Rules.allowsWorkflow(w.Name) || hc.decision == hooks.Allow && mode != core.PermPlan
	detail := workflowDetail(w, args, before)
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
	case mode == core.PermAuto && (allowed || ask == nil || taskFlag(cfg, UltracodeKey) || saved.AutoAllowed() || w.Approved(cfg.WorkflowsIn)):
		return e.autoJudge(ctx, cfg, permCall, workflowToolName, detail, false)
	}
	if mode == core.PermDontAsk {
		return refuse("Starting a workflow needs permission and the session is in dontAsk mode, so it was refused. %sAn allow rule Workflow(%s) in the settings can permit it; tell the user what you needed.", hc.asked, w.Name)
	}
	if !theirs {
		if r, done := e.permissionHook(ctx, cfg, ruled, ""); done {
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
	if mode != core.PermAuto || saved.AutoAllowed() {
		q.Options[0].Scope = core.ScopeOnce // else it allows workflows in auto mode from now on
	}
	again := ""
	if w.Known() && cfg.WorkflowsIn != "" && !ruled {
		again = "Yes, and don't ask again for " + w.Name + " in " + cfg.WorkflowsIn
		o := core.QuestionOption{Label: again}
		if w.Project != "" {
			o.Description = "asks again when the file changes"
		}
		q.Options = append(q.Options, o)
	}
	q.Options = append(q.Options, core.QuestionOption{Label: "No, and tell OnlyBash what to do differently (esc)", Scope: core.ScopeNo})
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
func workflowDetail(w saved.Workflow, args json.RawMessage, before int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", w.Name, w.Description)
	switch {
	case w.Project != "":
		fmt.Fprintf(&b, "From this repository: %s\n", w.File)
	case w.Bundled:
		b.WriteString("Comes with OnlyBash\n")
	case w.Plugin != "":
		fmt.Fprintf(&b, "From the plugin %s: %s\n", w.Plugin, w.File)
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
	if before > 0 {
		fmt.Fprintf(&b, "Goes on from an earlier run: up to %d %s kept\n", before, pluralWord(before, "answer is", "answers are"))
	}
	if size, ok := w.Research(args); ok {
		fmt.Fprintf(&b, "%s\n%d agents at a time.", size, agentsAtOnce())
	} else {
		fmt.Fprintf(&b, "It can start up to %d agents, %d at a time.", script.MaxAgents, agentsAtOnce())
	}
	fmt.Fprintf(&b, " Each works in this conversation's permission mode, or a stricter one.\n\n%s", strings.TrimRight(w.Source, "\n"))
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
	above := m.within.addAgent(usd)
	used, limit := m.spent()
	switch {
	case m.exec.MaxTokens > 0 && all >= m.exec.MaxTokens:
		return limitReached([]string{fmt.Sprintf("tokens %d/%d", all, m.exec.MaxTokens)})
	case limit > 0 && used >= limit:
		m.endAgents(m.usedUp(used, limit))
		return limitReached([]string{m.usedUp(used, limit)})
	case m.exec.MaxRuntimeSec > 0 && m.elapsed(time.Now()) >= time.Duration(m.exec.MaxRuntimeSec)*time.Second:
		return limitReached([]string{fmt.Sprintf("runtime %ds", m.exec.MaxRuntimeSec)})
	}
	m.warn(used, limit)
	return above
}

// typedWorkflow starts the workflow that the prompt "/name input" names, and
// returns what the model is told of it.
func (e *EngineImpl) typedWorkflow(ctx context.Context, cfg *Config, ws *Workspace, name, input string) (string, error) {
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
	r := e.startWorkflow(ctx, cfg, ws, w, args, "")
	if r.stop {
		return "", errs.Errorf("you said no, so it did not start")
	}
	if text, failed := r.Data["error"].(string); failed {
		return "", errors.New(text)
	}
	b, _ := json.Marshal(r.Data)
	return fmt.Sprintf("The user started the saved workflow %q (%s) with /%s. %s\n\nTell the user in one sentence that it runs; do nothing else for it now.", w.Name, w.Description, w.Name, b), nil
}
