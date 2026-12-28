package runtime_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func promptContext(mode core.AutonomyMode) runtime.PromptContext {
	return runtime.PromptContext{
		Mode:           mode,
		WorkspaceRoot:  "/data/sessions/ses_01/workspace",
		SessionID:      "ses_01",
		TranscriptPath: "/data/sessions/ses_01/memory/transcript.json",
		ArtifactDir:    "/data/sessions/ses_01/artifact",
		Executor:       "docker",
		DefaultTimeout: 120 * time.Second,
		MaxToolOutput:  65536,
		ApprovalPolicy: core.ApprovalSensitive,
		Tools: []model.ToolSchema{
			{
				Name:        "bash",
				Description: "Run a shell command.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"command":         map[string]any{"type": "string", "description": "Shell command line."},
						"timeout_seconds": map[string]any{"type": "integer", "description": "Optional limit."},
						"background":      map[string]any{"type": "boolean", "description": "Detach the command."},
					},
					"required": []string{"command"},
				},
			},
			{
				Name:        "read",
				Description: "Read a file.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{"type": "string", "description": "File path."},
					},
					"required": []string{"path"},
				},
			},
			{
				Name:        "transcript",
				Description: "Edit working memory.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"action": map[string]any{
							"type":        "string",
							"description": "Operation.",
							"enum":        []string{"append", "replace", "prune"},
						},
					},
					"required": []string{"action"},
				},
			},
			{
				Name:        "finish",
				Description: "End the run.",
				Parameters: map[string]any{
					"type":       "object",
					"properties": map[string]any{"answer": map[string]any{"type": "string", "description": "Final answer."}},
					"required":   []string{"answer"},
				},
			},
		},
		Budget: core.Resources{
			MaxTokens:  100000,
			UsedTokens: 25000,
			MaxCost:    5,
			UsedCost:   0.75,
			MaxRuntime: 3600,
			ElapsedSec: 600,
			StartedAt:  time.Unix(0, 0),
		},
	}
}

func TestPromptLength(t *testing.T) {
	t.Parallel()
	for _, mode := range []core.AutonomyMode{core.ModeGuided, core.ModeAdaptive, core.ModeAutonomous} {
		prompt := runtime.BuildSystemPrompt(promptContext(mode))
		words := len(strings.Fields(prompt))
		// Claude Code-style guidance (P16) with tools listed in one line
		// each; still far shorter than the reference's prompt.
		if words >= 1400 {
			t.Errorf("mode %s: prompt is %d words, want < 1400", mode, words)
		}
	}
}

func TestPromptContainsToolDocs(t *testing.T) {
	t.Parallel()
	prompt := runtime.BuildSystemPrompt(promptContext(core.ModeAdaptive))
	for _, want := range []string{
		"bash", "command", "timeout_seconds", "background",
		"read", "path", "transcript", "action", "finish", "answer",
		"required", "append", "replace", "prune",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing tool documentation %q", want)
		}
	}
}

func TestPromptContainsEnvironment(t *testing.T) {
	t.Parallel()
	prompt := runtime.BuildSystemPrompt(promptContext(core.ModeAutonomous))
	for _, want := range []string{
		"OnlyBash",
		"Workspace root: /data/sessions/ses_01/workspace",
		"relative to this root",
		"transcript.json",
		"editable",
		"Remaining: 75000 tokens",
		"$4.2500 spend",
		"Approval policy: sensitive",
		"Shell executor: docker",
		"artifact://",
		"120s",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	// The executor is named exactly as the executor reports it.
	ctx := promptContext(core.ModeAutonomous)
	ctx.Executor = "local"
	if got := runtime.BuildSystemPrompt(ctx); !strings.Contains(got, "Shell executor: local") {
		t.Errorf("executor name not surfaced: %s", got)
	}
}

func TestPromptNoPrescriptiveWorkflow(t *testing.T) {
	t.Parallel()
	banned := []string{
		"step 1", "step 2", "first,", "then,", "next,", "finally,",
		"you must first", "always do", "always start", "always run",
		"always check", "begin by", "start by", "proceed to",
		"workflow:", "your plan", "follow these steps", "in order:",
		"\n1.", "\n2.", "\n3.", "\n1)", "\n2)",
	}
	for _, mode := range []core.AutonomyMode{core.ModeGuided, core.ModeAdaptive, core.ModeAutonomous} {
		prompt := strings.ToLower(runtime.BuildSystemPrompt(promptContext(mode)))
		for _, phrase := range banned {
			if strings.Contains(prompt, phrase) {
				t.Errorf("mode %s: prompt contains prescriptive phrase %q", mode, phrase)
			}
		}
	}
}

func TestPromptModesChangeDetailNotProcedure(t *testing.T) {
	t.Parallel()
	guided := runtime.BuildSystemPrompt(promptContext(core.ModeGuided))
	adaptive := runtime.BuildSystemPrompt(promptContext(core.ModeAdaptive))
	autonomous := runtime.BuildSystemPrompt(promptContext(core.ModeAutonomous))

	if len(guided) <= len(autonomous) {
		t.Errorf("guided prompt should explain more than autonomous (%d vs %d bytes)", len(guided), len(autonomous))
	}
	if !strings.Contains(guided, "Directories inside the workspace root") {
		t.Error("guided prompt should explain the directory layout")
	}
	if strings.Contains(autonomous, "Directories inside the workspace root") {
		t.Error("autonomous prompt should not repeat the guided directory walkthrough")
	}
	if !strings.Contains(guided, "no fixed pipeline") {
		t.Error("guided prompt should state that no pipeline is imposed")
	}
	// Every mode still delegates strategy and describes the tools.
	for name, prompt := range map[string]string{"guided": guided, "adaptive": adaptive, "autonomous": autonomous} {
		if !strings.Contains(prompt, "You choose your own strategy") {
			t.Errorf("%s prompt does not leave strategy to the model", name)
		}
		if !strings.Contains(prompt, "bash") || !strings.Contains(prompt, "transcript") {
			t.Errorf("%s prompt omits a tool", name)
		}
	}
}

func TestPromptUnknownModeFallsBack(t *testing.T) {
	t.Parallel()
	prompt := runtime.BuildSystemPrompt(promptContext("bogus"))
	if prompt == "" {
		t.Fatal("empty prompt")
	}
	if !strings.Contains(prompt, "You choose your own strategy") {
		t.Fatal("fallback prompt lost the tool section")
	}
}

func TestPromptNoTools(t *testing.T) {
	t.Parallel()
	ctx := promptContext(core.ModeAdaptive)
	ctx.Tools = nil
	prompt := runtime.BuildSystemPrompt(ctx)
	if !strings.Contains(prompt, "(none)") {
		t.Fatalf("expected an explicit empty tool list: %s", prompt)
	}
}

func TestPromptListsToolsCompactly(t *testing.T) {
	t.Parallel()
	ctx := promptContext(core.ModeAdaptive)
	ctx.Tools = append(ctx.Tools, model.ToolSchema{
		Name:        "long",
		Description: "Does one thing. More detail that belongs in the schema.\n- usage note",
	})
	prompt := runtime.BuildSystemPrompt(ctx)
	for _, want := range []string{
		"- bash(command*, background, timeout_seconds) — Run a shell command.",
		"- transcript(action* (append, replace, prune)) — Edit working memory.",
		"- long() — Does one thing.",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "belongs in the schema") || strings.Contains(prompt, "usage note") {
		t.Error("full tool descriptions belong in the schemas, not the prompt")
	}
}

func TestPromptStatesPermissionModeAndEnvironment(t *testing.T) {
	t.Parallel()
	ctx := promptContext(core.ModeAdaptive)
	ctx.PermissionMode = core.PermPlan
	ctx.Model = "m-1"
	ctx.GitRepo = true
	ctx.Now = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	prompt := runtime.BuildSystemPrompt(ctx)
	for _, want := range []string{"Permission mode: plan", "exit_plan_mode", "Model: m-1", "git repository", "Today's date: 2026-12-12", "Platform: "} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	for _, m := range []core.PermissionMode{core.PermAuto, core.PermManual, core.PermAcceptEdits, core.PermBypass, core.PermDontAsk} {
		ctx.PermissionMode = m
		if !strings.Contains(runtime.BuildSystemPrompt(ctx), "Permission mode: ") {
			t.Errorf("mode %s not stated", m)
		}
	}
}

// Card #440: a model started "a subagent in the background" with spawn_session.
func TestPromptSaysWhatSessionsAreFor(t *testing.T) {
	t.Parallel()
	p := promptContext(core.ModeAdaptive)
	for _, c := range []struct {
		names []string
		want  bool
	}{{[]string{"task", "spawn_session"}, true}, {[]string{"task"}, false}, {[]string{"spawn_session"}, false}} {
		p.Tools = nil
		for _, n := range c.names {
			p.Tools = append(p.Tools, model.ToolSchema{Name: n, Description: "x"})
		}
		if got := runtime.BuildSystemPrompt(p); strings.Contains(got, "a subagent, an agent or a helper with task") != c.want {
			t.Errorf("%v: want the line %v", c.names, c.want)
		}
	}
}

func TestPromptSections(t *testing.T) {
	t.Parallel()
	prompt := runtime.BuildSystemPrompt(promptContext(core.ModeAdaptive))
	for _, want := range []string{"## System", "## Doing tasks", "## Executing actions with care", "## Using your tools", "## Tone and style", "## Environment", "## Tools", "## Working memory", "## Budget", "## Finishing"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing section %q", want)
		}
	}
}

func TestPromptListsExtraDirs(t *testing.T) {
	t.Parallel()
	ctx := promptContext(core.ModeAdaptive)
	ctx.ExtraDirs = []string{"/srv/shared"}
	if p := runtime.BuildSystemPrompt(ctx); !strings.Contains(p, "additional folders: /srv/shared") {
		t.Fatal("extra folder not stated")
	}
}

// TestPromptUnlimitedBudget: a subagent with no budget shows "unlimited",
// never a negative remainder that would make the model refuse to work.
func TestPromptUnlimitedBudget(t *testing.T) {
	t.Parallel()
	ctx := promptContext(core.ModeAutonomous)
	ctx.Budget = core.Resources{} // every limit 0 = unlimited
	prompt := runtime.BuildSystemPrompt(ctx)
	if !strings.Contains(prompt, "Remaining: unlimited tokens, unlimited spend, unlimited wall time.") {
		t.Fatalf("unlimited budget not rendered as unlimited:\n%s", prompt)
	}
	if strings.Contains(prompt, "tokens, $0.0000") || strings.Contains(prompt, "Hard limits") {
		t.Fatalf("unlimited budget leaked finite/negative wording:\n%s", prompt)
	}
}

// Card #457: a model types python, and lost a step where only python3 is.
func TestPromptNamesPython3(t *testing.T) {
	const line = "There is no python command here, only python3."
	for _, only := range []bool{true, false} {
		if got := runtime.BuildSystemPrompt(runtime.PromptContext{OnlyPython3: only}); strings.Contains(got, line) != only {
			t.Errorf("only python3 %v: the prompt has the line: %v", only, !only)
		}
	}
}
