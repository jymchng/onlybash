package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/tui"
)

func init() { subcommands["task"] = runTask }

// runTask dispatches `onlybash task <subcommand>`.
func runTask(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, taskUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "submit":
		return taskSubmit(rest, stdout, stderr)
	case "get", "show":
		return taskGet(rest, stdout, stderr)
	case "list", "ls":
		return taskList(rest, stdout, stderr)
	case "watch":
		return taskWatch(rest, stdout, stderr)
	case "cancel":
		return taskCancel(rest, stdout, stderr)
	case "result":
		return taskResult(rest, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, taskUsage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "onlybash task: unknown subcommand %q%s\n\n%s", sub, didYouMean("task", sub), taskUsage)
		return exitUsage
	}
}

const taskUsage = `usage: onlybash task <command> [flags] [args]

Commands:
  submit [--agent ID] [--mode M] [--idempotency-key K] <prompt>
  get <task_id>
  list [--agent ID] [--state S] [--limit N]
  watch <task_id>      Stream events until the task finishes
  cancel <task_id>
  result <task_id>
`

// taskSubmit implements `onlybash task submit`.
func taskSubmit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash task submit", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	agent := fs.String("agent", "", "agent id (an ephemeral agent is created when empty)")
	model := fs.String("model", "", "model for the ephemeral agent")
	provider := fs.String("provider", "", "provider for the ephemeral agent")
	mode := fs.String("mode", "", "autonomy mode override")
	idem := fs.String("idempotency-key", "", "idempotency key for safe replay")
	wait := fs.Bool("wait", false, "watch the task after submitting")

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	prompt := joinPrompt(rest)
	if prompt == "" {
		return usageError(stderr, "task submit: a prompt is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)

	agentID, err := ensureAgent(ctx, c, *agent, *model, *provider, *mode)
	if err != nil {
		return fail(stderr, err)
	}
	in := client.TaskSubmit{Input: prompt}
	if *mode != "" {
		m, merr := core.ParseAutonomyMode(*mode)
		if merr != nil {
			return usageError(stderr, "task submit: %v", merr)
		}
		in.Execution = &core.ExecutionConfig{Mode: m}
	}
	ref, err := c.SubmitTask(ctx, agentID, in, *idem)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		_ = emitJSON(stdout, ref)
	} else {
		fmt.Fprintf(stdout, "task %s  state=%s\n", ref.TaskID, ref.State)
	}
	if *wait {
		return watchTask(ctx, c, ref.TaskID, stdout, stderr, cf.json)
	}
	return exitOK
}

// taskGet implements `onlybash task get`.
func taskGet(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash task get", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "task get: exactly one task id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	task, err := newAPIClient(cf).GetTask(ctx, rest[0])
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, task); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	st := newStyle(stdout)
	fmt.Fprintf(stdout, "%s  %s\n", st.bold(task.ID), task.State)
	fmt.Fprintf(stdout, "  agent      %s\n", task.AgentID)
	if task.SessionID != "" {
		fmt.Fprintf(stdout, "  session    %s\n", task.SessionID)
	}
	fmt.Fprintf(stdout, "  created    %s\n", formatTime(task.CreatedAt))
	if task.FinishedAt != nil {
		fmt.Fprintf(stdout, "  finished   %s\n", formatTime(*task.FinishedAt))
	}
	fmt.Fprintf(stdout, "  input      %s\n", truncateRunes(task.Input, 160))
	if task.Result != "" {
		fmt.Fprintf(stdout, "  result     %s\n", truncateRunes(task.Result, 160))
	}
	if task.Error != "" {
		fmt.Fprintf(stdout, "  error      %s\n", task.Error)
	}
	return exitOK
}

// taskList implements `onlybash task list`.
func taskList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash task list", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	agent := fs.String("agent", "", "filter by agent id")
	state := fs.String("state", "", "filter by state")
	limit := fs.String("limit", "", "maximum results")

	code, ok, _ := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	filter := map[string]string{"agent_id": *agent, "state": *state, "limit": *limit}

	ctx, cancel := signalContext()
	defer cancel()
	tasks, err := newAPIClient(cf).ListTasks(ctx, filter)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, map[string]any{"tasks": tasks}); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if len(tasks) == 0 {
		fmt.Fprintln(stdout, "no tasks")
		return exitOK
	}
	rows := make([][]string, 0, len(tasks))
	for _, t := range tasks {
		rows = append(rows, []string{t.ID, string(t.State), t.AgentID, truncateRunes(t.Input, 40), formatTime(t.CreatedAt)})
	}
	printTable(stdout, []string{"ID", "STATE", "AGENT", "INPUT", "CREATED"}, rows)
	return exitOK
}

// taskWatch implements `onlybash task watch`: it streams events until terminal.
func taskWatch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash task watch", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "task watch: exactly one task id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	return watchTask(ctx, newAPIClient(cf), rest[0], stdout, stderr, cf.json)
}

// watchTask streams task events to out until a terminal event. In JSON mode it
// writes one JSON object per line; otherwise it prints human-readable progress.
func watchTask(ctx context.Context, c *client.Client, taskID string, stdout, stderr io.Writer, asJSON bool) int {
	st := newStyle(stdout)
	start := time.Now()
	var tools int
	var tokens int64
	var cost float64
	var failed, cancelled, terminal bool
	err := c.FollowEvents(ctx, taskID, 0, func(ev *core.Event) {
		switch ev.Type {
		case "task.completed", "task.failed", "task.cancelled":
			terminal = true
		}
		if asJSON {
			_ = emitJSON(stdout, ev)
			return
		}
		switch ev.Type {
		case "tool.start":
			tools++
			tool, _ := ev.Data["tool"].(string)
			cmd, _ := ev.Data["command"].(string)
			if cmd != "" {
				fmt.Fprintf(stdout, "  ⏺ %s  %s\n", tool, truncateRunes(cmd, 100))
			} else {
				fmt.Fprintf(stdout, "  ⏺ %s\n", tool)
			}
		case "task.completed":
			// Capture the resource snapshot for the summary line. The event is
			// also emitted by the runtime, but the executor's copy is the one
			// that reaches this stream.
			if n, ok := ev.Data["tokens"].(float64); ok {
				tokens = int64(n)
			}
			if v, ok := ev.Data["cost_usd"].(float64); ok {
				cost = v
			}
		case "approval.required":
			fmt.Fprintln(stdout, st.accent("  ⚠ approval required"))
		case "task.failed":
			failed = true
			msg, _ := ev.Data["error"].(string)
			fmt.Fprintf(stderr, "onlybash: task failed: %s\n", msg)
		case "task.cancelled":
			cancelled = true
			fmt.Fprintln(stdout, "■ CANCELLED")
		}
	})
	if failed {
		return exitError
	}
	if cancelled {
		return exitOK
	}
	// JSON mode keeps its old behaviour: a terminal event is reported as
	// the task's result, only a connection error is a failure.
	if err != nil && !(asJSON && terminal) {
		return fail(stderr, err)
	}
	return watchFinish(ctx, c, taskID, stdout, stderr, asJSON, start, tools, tokens, cost)
}

// watchFinish prints a final summary once the stream closes.
func watchFinish(ctx context.Context, c *client.Client, taskID string, stdout, stderr io.Writer, asJSON bool, start time.Time, tools int, tokens int64, cost float64) int {
	task, err := c.GetTask(ctx, taskID)
	if err != nil {
		if asJSON {
			_ = emitJSON(stdout, map[string]string{"task_id": taskID, "state": "UNKNOWN"})
			return exitOK
		}
		return fail(stderr, err)
	}
	if asJSON {
		_ = emitJSON(stdout, task)
		return exitOK
	}
	elapsed := time.Since(start).Round(time.Second)
	st := newStyle(stdout)
	switch task.State {
	case core.TaskCompleted:
		fmt.Fprintf(stdout, "  Thought for %s, %d %s\n\n", elapsed, tools, plural(tools, "tool call", "tool calls"))
		if task.Result != "" {
			fmt.Fprintf(stdout, "● %s\n", indentContinuation(task.Result, "  "))
		}
		detail := ""
		if tokens > 0 {
			detail = fmt.Sprintf(" · %s tokens", humanTokens(tokens))
		}
		if cost > 0 {
			detail += " · " + tui.Dollars(cost)
		}
		fmt.Fprintf(stdout, "\n%s\n", st.dim(fmt.Sprintf("✻ %s for %s%s", costVerb(0), elapsed, detail)))
	case core.TaskFailed:
		fmt.Fprintf(stderr, "✗ failed after %s: %s\n", elapsed, task.Error)
		return exitError
	case core.TaskCancelled:
		fmt.Fprintf(stdout, "■ cancelled after %s\n", elapsed)
	default:
		fmt.Fprintf(stdout, "· %s after %s\n", task.State, elapsed)
	}
	return exitOK
}

// plural returns one or other depending on n.
func plural(n int, one, other string) string {
	if n == 1 {
		return one
	}
	return other
}

// costVerb rotates the playful turn-summary verb.
func costVerb(turn int) string {
	verbs := []string{"Brewed", "Pondered", "Noodled", "Marinated", "Simmered", "Cogitated"}
	return verbs[turn%len(verbs)]
}

// indentContinuation indents every line after the first by prefix.
func indentContinuation(text, prefix string) string {
	return strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n"+prefix)
}

// taskCancel implements `onlybash task cancel`.
func taskCancel(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash task cancel", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "task cancel: exactly one task id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	if err := newAPIClient(cf).CancelTask(ctx, rest[0]); err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		_ = emitJSON(stdout, map[string]string{"cancelled": rest[0]})
		return exitOK
	}
	fmt.Fprintf(stdout, "cancelled task %s\n", rest[0])
	return exitOK
}

// taskResult implements `onlybash task result`.
func taskResult(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash task result", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "task result: exactly one task id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	res, err := newAPIClient(cf).Result(ctx, rest[0])
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, res); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	fmt.Fprintln(stdout, res.Output)
	return exitOK
}

// truncateRunes shortens s to n runes, appending an ellipsis when cut.
//
//go:noinline
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
