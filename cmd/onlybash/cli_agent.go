package main

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func init() { subcommands["agent"] = runAgent }

// runAgent dispatches `onlybash agent <subcommand>`.
func runAgent(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, agentUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "create":
		return agentCreate(rest, stdout, stderr)
	case "list", "ls":
		return agentList(rest, stdout, stderr)
	case "get", "show":
		return agentGet(rest, stdout, stderr)
	case "delete", "rm":
		return agentDelete(rest, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, agentUsage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "onlybash agent: unknown subcommand %q%s\n\n%s", sub, didYouMean("agent", sub), agentUsage)
		return exitUsage
	}
}

const agentUsage = `usage: onlybash agent <command> [flags]

Commands:
  create   Create an agent
  list     List agents (auto-created agents are hidden; --all shows them)
  get      Show one agent
  delete   Delete an agent
`

// agentCreate implements `onlybash agent create`.
func agentCreate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash agent create", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	name := fs.String("name", "", "agent name (required)")
	model := fs.String("model", defaultModel(), "model identifier")
	provider := fs.String("provider", defaultProvider(), "model provider")
	description := fs.String("description", "", "human-readable description")
	mode := fs.String("mode", string(core.ModeAutonomous), "autonomy mode: guided|adaptive|autonomous")
	maxBudget := fs.Float64("max-budget", 0, "maximum spend in USD (0 = unlimited)")
	maxRuntime := fs.Int("max-runtime", 0, "maximum wall-clock seconds (0 = unlimited)")
	capabilities := fs.String("capabilities", "", "comma-separated capability list")
	systemPrompt := fs.String("system-prompt", "", "system prompt")

	code, ok, _ := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if *name == "" {
		return usageError(stderr, "agent create: --name is required")
	}
	autonomy, err := core.ParseAutonomyMode(*mode)
	if err != nil {
		return usageError(stderr, "agent create: %v", err)
	}

	exec := core.DefaultExecutionConfig()
	exec.Mode = autonomy
	exec.MaxBudgetUSD = *maxBudget
	exec.MaxRuntimeSec = *maxRuntime

	in := client.AgentCreate{
		Name:         *name,
		Description:  *description,
		Model:        *model,
		Provider:     *provider,
		Runtime:      core.RuntimeFreehand,
		SystemPrompt: *systemPrompt,
		Execution:    exec,
		Capabilities: splitCSV(*capabilities),
	}

	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)
	ag, err := c.CreateAgent(ctx, in)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, ag); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "created agent %s  %s  mode=%s  max_budget=%s\n",
		ag.ID, ag.Name, ag.Execution.Mode, formatBudget(ag.Execution.MaxBudgetUSD))
	return exitOK
}

// agentList implements `onlybash agent list`.
func agentList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash agent list", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	name := fs.String("name", "", "filter by name")
	limit := fs.String("limit", "", "maximum results")
	all := fs.Bool("all", false, "include auto-created agents (hidden by default)")

	code, ok, _ := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	limitN := 0
	if *limit != "" {
		n, err := strconv.Atoi(*limit)
		if err != nil || n < 0 {
			return usageError(stderr, "agent list: --limit must be a non-negative number")
		}
		limitN = n
	}
	filter := client.AgentListFilter{Name: *name, HideAuto: !*all, Limit: limitN}

	ctx, cancel := signalContext()
	defer cancel()
	agents, err := newAPIClient(cf).ListAgents(ctx, filter)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, map[string]any{"agents": agents}); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if len(agents) == 0 {
		fmt.Fprintln(stdout, "no agents")
		return exitOK
	}
	rows := make([][]string, 0, len(agents))
	for _, a := range agents {
		rows = append(rows, []string{a.ID, a.Name, a.Model, string(a.Execution.Mode), formatTime(a.CreatedAt)})
	}
	printTable(stdout, []string{"ID", "NAME", "MODEL", "MODE", "CREATED"}, rows)
	return exitOK
}

// agentGet implements `onlybash agent get`.
func agentGet(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash agent get", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "agent get: exactly one agent id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	ag, err := newAPIClient(cf).GetAgent(ctx, rest[0])
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, ag); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	st := newStyle(stdout)
	fmt.Fprintf(stdout, "%s  %s\n", st.bold(ag.ID), ag.Name)
	fmt.Fprintf(stdout, "  model      %s (%s)\n", ag.Model, ag.Provider)
	fmt.Fprintf(stdout, "  runtime    %s\n", ag.Runtime)
	fmt.Fprintf(stdout, "  mode       %s\n", ag.Execution.Mode)
	fmt.Fprintf(stdout, "  budget     %s / %s\n", formatBudget(ag.Execution.MaxBudgetUSD), formatRuntime(ag.Execution.MaxRuntimeSec))
	fmt.Fprintf(stdout, "  version    %d\n", ag.Version)
	if ag.Description != "" {
		fmt.Fprintf(stdout, "  about      %s\n", ag.Description)
	}
	if len(ag.Capabilities) > 0 {
		fmt.Fprintf(stdout, "  abilities  %v\n", ag.Capabilities)
	}
	return exitOK
}

// agentDelete implements `onlybash agent delete`.
func agentDelete(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash agent delete", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "agent delete: exactly one agent id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	if err := newAPIClient(cf).DeleteAgent(ctx, rest[0]); err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		_ = emitJSON(stdout, map[string]string{"deleted": rest[0]})
		return exitOK
	}
	fmt.Fprintf(stdout, "deleted agent %s\n", rest[0])
	return exitOK
}

// formatBudget renders an execution budget, with 0 as unlimited.
func formatBudget(usd float64) string {
	if usd <= 0 {
		return "unlimited"
	}
	return fmt.Sprintf("$%.2f", usd)
}

// formatRuntime renders an execution wall-clock limit, with 0 as unlimited.
func formatRuntime(sec int) string {
	if sec <= 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%ds", sec)
}

// splitCSV splits a comma-separated list, trimming blanks.
func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	out := []string{}
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// compile-time assertion that the client types used here stay in sync.
var _ = client.AgentCreate{}
