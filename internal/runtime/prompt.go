package runtime

import (
	"fmt"
	goruntime "runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	hostshell "github.com/jymchng/onlybash/internal/shell"
)

// PromptContext is the environment description handed to BuildSystemPrompt.
// It is a snapshot for one model turn, so the prompt reports the budget that
// remains at that moment.
type PromptContext struct {
	// OnlyPython3: a model types python, and loses a step where there is none.
	OnlyPython3 bool
	// Mode selects how much environment detail is included. It does not
	// select a procedure; the model chooses its own strategy in every mode.
	Mode core.AutonomyMode
	// WorkspaceRoot is the absolute workspace the model operates in.
	WorkspaceRoot string
	// SessionID identifies the session.
	SessionID string
	// ControlSocket is the session's control socket path ("" omits it).
	ControlSocket string
	// TranscriptPath is the editable working-memory file.
	TranscriptPath string
	// ArtifactDir is where artifact:// references resolve.
	ArtifactDir string
	// Executor names the isolation backend ("local", "docker", "none").
	Executor string
	// Tools is the set of tools currently registered.
	Tools []model.ToolSchema
	// DefaultTimeout applies when a bash call omits timeout_seconds.
	DefaultTimeout time.Duration
	// MaxToolOutput caps a single tool result in bytes.
	MaxToolOutput int
	// ApprovalPolicy is "never", "sensitive" or "always".
	ApprovalPolicy string
	// Budget snapshots the run's resources.
	Budget core.Resources
	// SpendUnknown says a dollar budget is set but the model has no price,
	// so the budget's remaining spend would be a false figure.
	SpendUnknown bool
	// PermissionMode is the mode in force for this turn ("" omits it).
	PermissionMode core.PermissionMode
	// Ultracode says whether the model plans workflows ("" omits it).
	Ultracode string
	// Servers are lines about MCP servers that failed, or are back.
	Servers string
	// Model names the model answering this turn ("" omits it).
	Model string
	// GitRepo reports that the workspace is a git repository.
	GitRepo bool
	// Now is the turn's time; its date is stated ("zero" omits it).
	Now time.Time
	// ExtraDirs are absolute folders outside the workspace the file tools
	// may use (--add-dir, permissions.additionalDirectories).
	ExtraDirs []string
	// Todos is the task list the model last recorded (todo_write), carried
	// from earlier turns so it survives a new turn or a compaction.
	Todos []TodoItem
	// OmitVolatile leaves out what changes during a conversation (the
	// permission mode, the task list and the remaining budget) so the system
	// prompt stays byte-identical and the provider's prompt cache holds;
	// BuildTurnContext renders those parts for the newest message instead
	// (PRD-044).
	OmitVolatile bool
	// OwnRules are the person's rules for auto mode, when they are to be said.
	OwnRules string
	// Moved takes what belongs to a person, a folder or a computer, instead
	// of the prompt (moved_sections.go); nil leaves it there.
	Moved *calls.Builder
	// Style is the output style the conversation started with, if any.
	Style *core.OutputStyle
}

// BuildSystemPrompt renders the system prompt. Its sections follow the
// structure of Claude Code's (identity, system, doing tasks, care with
// actions, tool use, tone, environment) in OnlyBash's own wording, and add
// what the Freehand runtime owns: working memory, budget and finishing.
//
// It gives guidance, never a workflow: no numbered plan, no "first do X" and
// no prescribed order of operations. Modes only change how much of the
// environment is explained. Tools are listed by name, parameters and one-line
// summary; their full descriptions travel with each tool's schema.
func BuildSystemPrompt(p PromptContext) string {
	mode := p.Mode
	if !mode.Valid() {
		mode = core.ModeAdaptive
	}
	var b calls.Builder

	b.WriteString(promptIdentity)
	b.WriteString(promptSystem)
	if p.Style == nil || keepsCoding(p.Style) {
		b.WriteString(promptDoingTasks)
	}
	b.WriteString(promptCare)
	b.WriteString(promptToolUse)
	if slices.ContainsFunc(p.Tools, func(t model.ToolSchema) bool { return t.Name == "spawn_session" }) &&
		slices.ContainsFunc(p.Tools, func(t model.ToolSchema) bool { return t.Name == "task" }) {
		b.WriteString(promptSessions)
	}
	b.WriteString(promptTone)
	if p.Style != nil && p.Style.Prompt != "" {
		b.WriteString("\n## Output style\n" + styleText(p.Style))
	}

	if p.Moved == nil {
		writeEnvironment(&b, &p, mode)
	} else {
		writeEnvironment(p.Moved, &p, mode)
		if p.TranscriptPath != "" {
			fmt.Fprintf(p.Moved, "Your editable working memory: %s\n", p.TranscriptPath)
		}
		p.TranscriptPath = ""
	}

	b.WriteString("\n## Tools\n")
	b.WriteString("You choose your own strategy and may write and run scripts. The tools currently registered are below; * marks a required parameter, and each tool's full description comes with its schema.\n")
	if len(p.Tools) == 0 {
		b.WriteString("- (none)\n")
	} else {
		writeToolDocs(&b, p.Tools)
	}
	if p.DefaultTimeout > 0 {
		fmt.Fprintf(&b, "Each bash call accepts an optional timeout_seconds and may run in the background; when no timeout is given, %s applies.\n", formatSeconds(p.DefaultTimeout))
	} else {
		b.WriteString("Each bash call accepts an optional timeout_seconds and may run in the background.\n")
	}

	b.WriteString("\n## Working memory\n")
	if p.TranscriptPath != "" {
		fmt.Fprintf(&b, "%s is editable working memory, not operational state. You may append to it, replace it, or prune and summarise entries that no longer matter; the infrastructure checkpoints state independently.\n", p.TranscriptPath)
	} else {
		b.WriteString("The transcript is editable working memory. You may append to it, replace it, or prune and summarise it; the infrastructure checkpoints state independently.\n")
	}
	if !p.OmitVolatile {
		writeTodos(&b, p.Todos)
	}

	b.WriteString("\n## Budget\n")
	writeBudget(&b, p.Budget, p.ApprovalPolicy, !p.OmitVolatile)

	b.WriteString("\n## Finishing\n")
	b.WriteString("A turn with no tool calls ends the run: its text is the final answer. In guided mode you may also call the finish tool with your answer. If you run out of budget, turns or wall time the run stops where it is, so keep the transcript and workspace able to reconstruct your progress.\n")

	return b.String()
}

// writeEnvironment says where the agent works. Little of it is the same for
// two people.
func writeEnvironment(b *calls.Builder, p *PromptContext, mode core.AutonomyMode) {
	b.WriteString("\n## Environment\n")
	fmt.Fprintf(b, "Workspace root: %s\n", p.WorkspaceRoot)
	if len(p.ExtraDirs) > 0 {
		fmt.Fprintf(b, "Paths passed to a file tool are relative to this root, or absolute inside these additional folders: %s. Other absolute paths are rejected.\n", strings.Join(p.ExtraDirs, ", "))
	} else {
		b.WriteString("Every path passed to a file tool is relative to this root; absolute paths outside it are rejected.\n")
	}
	if p.GitRepo {
		b.WriteString("The workspace is a git repository.\n")
	}
	fmt.Fprintf(b, "Platform: %s\n", goruntime.GOOS)
	if p.OnlyPython3 {
		b.WriteString("There is no python command here, only python3.\n")
	}
	if goruntime.GOOS == "windows" {
		if hostshell.IsCmd(hostshell.Path()) {
			b.WriteString("Shell: cmd.exe, because Git for Windows is not installed. Write commands in cmd syntax, not for sh.\n")
		} else {
			b.WriteString("Shell: Git Bash. Drives are /c/..., and native programs also take C:/... paths. sed -i turns Windows line ends (CRLF) into LF: write sed -b -i, which keeps them.\n")
		}
	}
	if !p.Now.IsZero() {
		fmt.Fprintf(b, "Today's date: %s\n", p.Now.Format("2006-01-02"))
	}
	if p.Model != "" {
		fmt.Fprintf(b, "Model: %s\n", p.Model)
	}
	if p.SessionID != "" {
		fmt.Fprintf(b, "Session: %s\n", p.SessionID)
	}
	if p.ControlSocket != "" {
		fmt.Fprintf(b, "Control socket: uds:%s (other agents on this machine, such as Codex, Claude Code or other OnlyBash sessions, message this session there, e.g. `onlybash msg %s \"…\"`)\n", p.ControlSocket, p.SessionID)
	}
	if p.Executor != "" {
		fmt.Fprintf(b, "Shell executor: %s\n", p.Executor)
	}
	if line := permissionLine(p.PermissionMode); line != "" && !p.OmitVolatile {
		b.WriteString(line + "\n")
	}
	if p.ArtifactDir != "" {
		fmt.Fprintf(b, "Artifacts are written under %s and referenced as artifact://<session>/<name>.\n", p.ArtifactDir)
	}
	if p.MaxToolOutput > 0 {
		fmt.Fprintf(b, "A single tool result is capped at %d bytes; redirect large output to a file and read it in pieces.\n", p.MaxToolOutput)
	}

	if mode == core.ModeGuided && p.TranscriptPath != "" {
		b.WriteString("\nDirectories inside the workspace root:\n")
		fmt.Fprintf(b, "- %s — scratch space for code, inputs and generated files.\n", p.WorkspaceRoot)
		if p.ArtifactDir != "" {
			fmt.Fprintf(b, "- %s — durable artifacts.\n", p.ArtifactDir)
		}
		fmt.Fprintf(b, "- %s — your editable working memory.\n", p.TranscriptPath)
		b.WriteString("Shell commands run through the configured executor with the workspace as working directory. Interactive or long-lived processes can be started in the background. There is no fixed pipeline to follow; the mode only gives you more context.\n")
	}
	if mode == core.ModeAutonomous {
		b.WriteString("You control execution order, working-memory management and delegation within the enforced limits.\n")
	}
}

// permissionLine tells the model the permission mode in force, so it can
// work with it instead of discovering it through refusals.
func permissionLine(m core.PermissionMode) string {
	switch m {
	case core.PermAuto:
		return "Permission mode: auto. Actions run without asking; ones judged risky are refused with a reason."
	case core.PermManual:
		return "Permission mode: manual. The user approves file edits, commands that change things, web requests and MCP calls before they run."
	case core.PermAcceptEdits:
		return "Permission mode: accept edits. File edits and simple file operations run without asking; other commands that change things ask the user."
	case core.PermPlan:
		return "Permission mode: plan. Read-only: read, search and research freely, but nothing that changes files or state will run; tests and builds may, when they are allowed. When a change is ready to propose, present it with exit_plan_mode; a question is simply answered."
	case core.PermBypass:
		return "Permission mode: bypass permissions. Nothing asks for approval except what an ask rule names (deny rules still apply), so take extra care with actions that are hard to undo."
	case core.PermDontAsk:
		return "Permission mode: don't ask. Actions the user has not allowed in advance are refused without a prompt; work within what is allowed."
	}
	return ""
}

func writeToolDocs(b *calls.Builder, tools []model.ToolSchema) {
	for _, t := range tools {
		props, required := schemaProperties(t.Parameters)
		names := sortedKeys(props)
		sort.SliceStable(names, func(i, j int) bool { return required[names[i]] && !required[names[j]] })
		for i, n := range names {
			if required[n] {
				names[i] = n + "*"
			}
			if _, detail := describeProperty(props[n]); strings.Contains(detail, "One of: ") {
				names[i] += " (" + strings.TrimSuffix(detail[strings.LastIndex(detail, "One of: ")+len("One of: "):], ".") + ")"
			}
		}
		fmt.Fprintf(b, "- %s(%s) — %s\n", t.Name, strings.Join(names, ", "), summary(t.Description))
	}
}

// summary is a description's first sentence: the line the prompt lists.
func summary(desc string) string {
	desc = strings.TrimSpace(desc)
	if desc == "" {
		return "No description provided."
	}
	if i := strings.IndexByte(desc, '\n'); i >= 0 {
		desc = strings.TrimSpace(desc[:i])
	}
	if i := strings.Index(desc, ". "); i >= 0 {
		desc = desc[:i+1]
	}
	return desc
}

func schemaProperties(params map[string]any) (map[string]any, map[string]bool) {
	required := map[string]bool{}
	if params == nil {
		return nil, required
	}
	if raw, ok := params["required"].([]any); ok {
		for _, r := range raw {
			if s, ok := r.(string); ok {
				required[s] = true
			}
		}
	} else if raw, ok := params["required"].([]string); ok {
		for _, s := range raw {
			required[s] = true
		}
	}
	props := map[string]any{}
	switch v := params["properties"].(type) {
	case map[string]any:
		props = v
	case map[string]map[string]any:
		for k, p := range v {
			props[k] = p
		}
	}
	return props, required
}

func describeProperty(raw any) (kind, detail string) {
	m, ok := raw.(map[string]any)
	if !ok {
		return "value", ""
	}
	if k, ok := m["type"].(string); ok {
		kind = k
	}
	if d, ok := m["description"].(string); ok {
		detail = d
	}
	var vals []string
	switch enum := m["enum"].(type) {
	case []any:
		for _, e := range enum {
			vals = append(vals, fmt.Sprint(e))
		}
	case []string:
		vals = enum
	}
	if len(vals) > 0 {
		detail = strings.TrimSpace(detail + " One of: " + strings.Join(vals, ", ") + ".")
	}
	return kind, strings.TrimSpace(detail)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeBudget(b *calls.Builder, res core.Resources, approval string, remaining bool) {
	if remaining {
		writeRemaining(b, res, false)
	}
	writeApproval(b, res, approval)
}

// writeRemaining states the budget left at this turn.
func writeRemaining(b *calls.Builder, res core.Resources, spendUnknown bool) {
	// A zero limit means unlimited (a delegated subagent carries no budget);
	// never print a negative "remaining" that would tell the model it is out
	// of budget and make it refuse work.
	tokens := "unlimited"
	if res.MaxTokens > 0 {
		tokens = fmt.Sprintf("%d", res.MaxTokens-res.UsedTokens)
	}
	spend := "unlimited spend"
	if spendUnknown {
		spend = "spend not measured (no price for this model)"
	} else if res.MaxCost > 0 {
		spend = fmt.Sprintf("$%.4f spend", res.MaxCost-res.UsedCost)
	}
	wall := "unlimited"
	if res.MaxRuntime > 0 {
		wall = formatDuration(time.Duration(res.MaxRuntime)*time.Second - time.Duration(res.ElapsedSec)*time.Second)
	}
	fmt.Fprintf(b, "Remaining: %s tokens, %s, %s wall time.\n", tokens, spend, wall)
}

// writeApproval states the approval policy and the run's hard limits, which
// do not change during a run.
func writeApproval(b *calls.Builder, res core.Resources, approval string) {
	switch approval {
	case core.ApprovalAlways:
		b.WriteString("Approval policy: always. Actions are submitted for human approval before they run; a denial returns a tool result explaining why, and you may choose another approach.\n")
	case core.ApprovalNever:
		b.WriteString("Approval policy: never. Actions are not interrupted for approval; the sandbox and budgets remain enforced.\n")
	default:
		b.WriteString("Approval policy: sensitive. Destructive commands (such as rm -rf or sudo), writes outside the workspace and network use when disabled are submitted for human approval. A denial returns a tool result explaining why, and you may choose another approach.\n")
	}
	if res.MaxCost > 0 && res.MaxTokens > 0 && res.MaxRuntime > 0 {
		fmt.Fprintf(b, "Hard limits: %d tokens, $%.2f, %s.\n", res.MaxTokens, res.MaxCost, formatDuration(time.Duration(res.MaxRuntime)*time.Second))
	}
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "none left"
	}
	if d >= time.Hour {
		return fmt.Sprintf("%.1fh", d.Hours())
	}
	if d >= time.Minute {
		return fmt.Sprintf("%.0fm", d.Minutes())
	}
	return fmt.Sprintf("%.0fs", d.Seconds())
}

func formatSeconds(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%.0fs", d.Seconds())
}

// writeTodos renders the task list carried from earlier turns.
func writeTodos(b *calls.Builder, todos []TodoItem) {
	if len(todos) == 0 {
		return
	}
	b.WriteString("\n## Task list\n")
	b.WriteString("Your current todo list, carried from earlier turns:\n")
	for _, t := range todos {
		label := "pending"
		switch t.Status {
		case TodoInProgress:
			label = "in progress"
		case TodoCompleted:
			label = "completed"
		}
		line := t.Content
		if t.Status == TodoInProgress && t.ActiveForm != "" {
			line = t.ActiveForm
		}
		fmt.Fprintf(b, "- [%s] %s\n", label, line)
	}
}

// BuildTurnContext renders the parts of the environment that change during a
// conversation (permission mode, task list, remaining budget) as one
// <system-reminder> block. With OmitVolatile set on the system prompt, the
// runtime adds this block to the newest message of a request, after the
// prompt-cache breakpoints, so the cached prefix stays valid (PRD-044). It
// carries the same words the system prompt used to carry.
func BuildTurnContext(p PromptContext) string {
	var b calls.Builder
	b.WriteString("<system-reminder>\n")
	if line := permissionLine(p.PermissionMode); line != "" {
		b.WriteString(line + "\n")
	}
	if p.OwnRules != "" {
		b.WriteString("\n" + p.OwnRules)
	}
	if p.Ultracode != "" {
		b.WriteString(p.Ultracode + "\n")
	}
	b.WriteString(p.Servers)
	writeTodos(&b, p.Todos)
	b.WriteString("\n## Budget\n")
	writeRemaining(&b, p.Budget, p.SpendUnknown)
	b.WriteString("</system-reminder>")
	return b.String()
}
