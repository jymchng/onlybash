package main

// onlybash schedule (PRD-063): prompts that start at a time or repeatedly.

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/schedule"
)

func init() {
	subcommands["schedule"] = runSchedule
}

const scheduleUsage = `usage: onlybash ` + schedule.AddUsage + `
       onlybash schedule list | show ID | pause ID | resume ID | run ID | rm ID

A schedule starts a prompt once or repeatedly, in a new session of a folder
(default: this one) or in an existing session. Nobody is there to answer, so
what needs your approval is refused. Slots missed while the machine slept or
the daemon was down become one run. Repeating schedules expire after 30 days
unless --expires says otherwise. add asks you to confirm and needs a terminal.
` + schedule.Reboot + `
Times are this machine's local time. run starts one now; rm keeps the sessions.`

// scheduleTerminal reports whether a person can confirm; tests replace it.
var scheduleTerminal = func() bool { return isTerminal(os.Stdin) && isTerminal(os.Stderr) }

func runSchedule(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, scheduleUsage)
		return exitOK
	}
	switch args[0] {
	case "add":
		return scheduleAdd(args[1:], os.Stdin, stdout, stderr)
	case "list", "ls":
		return scheduleList(args[1:], stdout, stderr)
	case "show", "pause", "resume", "run", "rm":
		return scheduleOne(args[0], args[1:], stdout, stderr)
	}
	return usageError(stderr, "unknown schedule command %q%s\n\n%s", args[0], didYouMean("schedule", args[0]), scheduleUsage)
}

// cutCommon takes --server, --token and --json out of args, which add parses
// with the parser it shares with the TUI.
func cutCommon(args []string) (cf commonFlags, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		name, val, has := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if !strings.HasPrefix(args[i], "-") || (name != "server" && name != "token" && name != "json") {
			rest = append(rest, args[i])
			continue
		}
		if name == "json" {
			cf.json = !has || val == "true"
			continue
		}
		if !has {
			if i++; i == len(args) {
				return cf, nil, errs.Errorf("--%s needs a value", name)
			}
			val = args[i]
		}
		if name == "server" {
			cf.server = val
		} else {
			cf.token = val
		}
	}
	return cf, rest, nil
}

func scheduleAdd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if wantsHelp(args[:min(1, len(args))]) {
		fmt.Fprintln(stdout, scheduleUsage)
		return exitOK
	}
	cf, args, err := cutCommon(args)
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	dir, err := os.Getwd()
	if err != nil {
		return fail(stderr, err)
	}
	in, err := schedule.ParseAdd(args, dir)
	if err != nil {
		return usageError(stderr, "%v\n\n%s", err, scheduleUsage)
	}
	if !scheduleTerminal() {
		// Only people create schedules: an agent's shell has no terminal.
		return usageError(stderr, "schedule add asks you to confirm and needs a terminal")
	}
	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)
	v, err := c.CreateSchedule(ctx, in, true)
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stderr, "%s\n%s\n\nSave this schedule? (y/n) ", schedule.Card(v), schedule.Reboot)
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		fmt.Fprintln(stderr, "Not saved.")
		return exitError
	}
	if v, err = c.CreateSchedule(ctx, in, false); err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, v); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "✓ %s saved; first run %s\n", v.ID, schedule.Next(v.Schedule))
	return exitOK
}

func scheduleList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash schedule list", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		return usageError(stderr, "schedule list takes no arguments")
	}
	ctx, cancel := signalContext()
	defer cancel()
	list, err := newAPIClient(cf).ListSchedules(ctx)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, map[string]any{"schedules": list}); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if len(list) == 0 {
		fmt.Fprintln(stdout, "no schedules (add one with: onlybash schedule add --daily 09:00 \"…\")")
		return exitOK
	}
	rows := make([][]string, 0, len(list))
	for _, v := range list {
		last := "-"
		if r := v.LastRun(); r != nil {
			last = r.Outcome
		}
		rows = append(rows, []string{v.ID, schedule.Clean(v.Name), v.When(), schedule.Next(v.Schedule), last, schedule.Status(v.Schedule)})
	}
	printTable(stdout, []string{"ID", "NAME", "WHEN", "NEXT", "LAST RUN", "STATUS"}, rows)
	return exitOK
}

func scheduleOne(op string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash schedule "+op+" <id>", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "usage: onlybash schedule %s <id>", op)
	}
	ctx, cancel := signalContext()
	defer cancel()
	c, id := newAPIClient(cf), rest[0]
	var v *core.ScheduleView
	var err error
	switch op {
	case "rm":
		if err = c.DeleteSchedule(ctx, id); err == nil {
			fmt.Fprintf(stdout, "✓ %s removed; the sessions it made are kept\n", id)
			return exitOK
		}
	case "show":
		v, err = c.GetSchedule(ctx, id)
	default:
		v, err = c.ScheduleAction(ctx, id, op)
	}
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, v); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	switch op {
	case "show":
		fmt.Fprintf(stdout, "%s  %s\n%s", v.ID, schedule.Status(v.Schedule), schedule.Card(v))
		if len(v.Runs) > 0 {
			fmt.Fprintln(stdout, "runs:")
		}
		for i := len(v.Runs) - 1; i >= 0; i-- {
			fmt.Fprintln(stdout, "  "+schedule.RunLine(v.Runs[i]))
		}
	case "run":
		r := v.LastRun()
		fmt.Fprintf(stdout, "✓ %s started session %s (follow it with: onlybash attach %s)\n", id, r.SessionID, r.SessionID)
	default:
		fmt.Fprintf(stdout, "✓ %s is %s; next run %s\n", id, v.Status, schedule.Next(v.Schedule))
	}
	return exitOK
}
