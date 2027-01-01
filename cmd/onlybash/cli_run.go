package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/tui"
)

func init() { subcommands["run"] = runRun }

// runRun implements `onlybash run`: submit one task, stream it to completion and
// print the final result. It talks to an OnlyBash server over the HTTP API.
func runRun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash run", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	agent := fs.String("agent", "", "agent id (an ephemeral agent is created when empty)")
	model := fs.String("model", "", "model identifier")
	provider := fs.String("provider", "", "model provider")
	mode := fs.String("mode", string(core.ModeAutonomous), "autonomy mode: guided|adaptive|autonomous")
	idem := fs.String("idempotency-key", "", "idempotency key for safe replay")
	verbose := fs.Bool("verbose", false, "show running commands' new output lines on stderr (not with --json)")

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	prompt := joinPrompt(rest)
	if prompt == "" {
		return usageError(stderr, "run: a prompt is required")
	}
	autonomy, err := core.ParseAutonomyMode(*mode)
	if err != nil {
		return usageError(stderr, "run: %v", err)
	}

	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)

	agentID, err := ensureAgent(ctx, c, *agent, *model, *provider, string(autonomy))
	if err != nil {
		return fail(stderr, err)
	}
	if *model == "" {
		*model = defaultModel()
	}

	submission := client.TaskSubmit{Input: prompt, Execution: &core.ExecutionConfig{Mode: autonomy}}
	if cf.server == "" {
		if wd, err := os.Getwd(); err == nil {
			submission.Metadata = map[string]string{"project_dir": wd}
		}
	}
	ref, err := c.SubmitTask(ctx, agentID, submission, *idem)
	if err != nil {
		return fail(stderr, err)
	}

	var live *tui.LiveOutput
	if *verbose && !cf.json {
		live = tui.NewLiveOutput(stderr)
	}
	var failed, cancelled bool
	err = c.FollowEvents(ctx, ref.TaskID, 0, func(ev *core.Event) {
		live.See(ev)
		switch ev.Type {
		case "instructions.imports":
			fmt.Fprint(stderr, tui.ImportsLeftOut(ev.Data))
		case "instructions.cut":
			fmt.Fprintln(stderr, "⚠ "+tui.InstructionsCut(ev.Data))
		case "tool.start":
			tool, _ := ev.Data["tool"].(string)
			cmd, _ := ev.Data["command"].(string)
			fmt.Fprintf(stderr, "⏺ %-8s %s\n", tool, truncateRunes(cmd, 100))
		case "model.delta":
			// Streaming deltas are shown as they arrive only on a TTY;
			// piped output receives the final result once.
			if text, _ := tui.ShownDelta(ev); newStyle(stdout).enabled {
				fmt.Fprint(stdout, text)
			}
		case "model.retry":
			if line := tui.SignIn(ev.Data); line != "" {
				fmt.Fprintf(stderr, "↻ signing in again: %s\n", line)
				break
			}
			// PRD-045: say why the run is waiting.
			reason, _ := ev.Data["reason"].(string)
			delay, _ := ev.Data["delay_ms"].(float64)
			attempt, _ := ev.Data["attempt"].(float64)
			most, _ := ev.Data["max_attempts"].(float64)
			fmt.Fprintf(stderr, "↻ %s · retrying in %s · attempt %d/%d\n", truncateRunes(reason, 100), (time.Duration(delay) * time.Millisecond).Round(time.Second), int(attempt)+1, int(most))
		case "model.waiting":
			if said := tui.SilentProvider(ev.Data); said != "" {
				say(stderr, "↻ %s\n", said)
			}
		case "review.scope":
			if reused := tui.ReviewReused(ev.Data); reused != "" {
				fmt.Fprintf(stderr, "%s\n", reused)
			}
			if cut := tui.ReviewCut(ev.Data); cut != "" {
				fmt.Fprintf(stderr, "⚠ %s\n", cut)
			}
		case "model.fallback":
			say(stderr, "⚠ %s\n", tui.Fallback(ev.Data))
		case "skill.model":
			if said, problem := tui.SkillModel(ev.Data); problem {
				say(stderr, "⚠ %s\n", said)
			}
		case "hook.missed":
			say(stderr, "⚠ %s\n", tui.HookMissed(ev.Data))
		case "model.effort_off":
			fmt.Fprintf(stderr, "⚠ %s\n", tui.EffortOff(ev.Data))
		case "model.effort_limited":
			say(stderr, "⚠ %s\n", tui.EffortLimited(ev.Data))
		case "model.learned":
			say(stderr, "⚠ %s\n", tui.Learned(ev.Data))
		case "budget.unpriced":
			name, _ := ev.Data["model"].(string)
			limit, _ := ev.Data["max_cost"].(float64)
			say(stderr, "⚠ %s\n", tui.UnpricedBudget(name, limit))
		case "budget.warning":
			say(stderr, "⚠ %s\n", tui.BudgetWarning(ev.Data))
		case "storage.failed":
			say(stderr, "⚠ %s\n", tui.StorageFailed(ev))
		case "permission.unsaved":
			said, _ := ev.Data["message"].(string)
			say(stderr, "⚠ %s\n", said)
		case "task.failed":
			failed = true
			if part, _ := ev.Data["partial_output"].(string); part != "" && !newStyle(stdout).enabled && !cf.json {
				fmt.Fprintln(stdout, part) // a terminal has shown it
			}
			msg, _ := ev.Data["error"].(string)
			say(stderr, "onlybash: task failed: %s\n", msg)
		case "task.cancelled":
			cancelled = true
			fmt.Fprintln(stderr, "■ cancelled")
		}
	})
	switch {
	case failed:
		return exitError
	case cancelled:
		return exitOK
	case err != nil:
		return fail(stderr, err)
	}
	return runFinish(ctx, c, ref.TaskID, stdout, stderr, cf.json)
}

// runFinish prints the final result of a one-shot run.
func runFinish(ctx context.Context, c *client.Client, taskID string, stdout, stderr io.Writer, asJSON bool) int {
	res, err := c.Result(ctx, taskID)
	if err != nil {
		return fail(stderr, err)
	}
	if asJSON {
		_ = emitJSON(stdout, res)
		return exitOK
	}
	if newStyle(stdout).enabled && res.Output != "" {
		fmt.Fprintln(stdout)
	}
	if res.Output != "" {
		fmt.Fprintln(stdout, res.Output) // unbroken: it is there to be copied
	}
	return exitOK
}
