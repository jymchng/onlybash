package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
)

func init() { subcommands["usage"] = runUsage }

// runUsage implements `onlybash usage` (PRD-078).
func runUsage(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash usage [--days N | --all] [--project DIR] [--json]", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	days := fs.Int("days", 7, "how many days, today included")
	all := fs.Bool("all", false, "since the first day, by month")
	project := fs.String("project", "", "only the project of this folder (. for the current one)")
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		return usageError(stderr, "usage: unexpected arguments: %v", rest)
	}
	if *days < 1 {
		return usageError(stderr, "usage: --days must be at least 1")
	}
	if *all {
		*days = 0
	}
	if *project != "" {
		dir, err := filepath.Abs(*project)
		if err != nil {
			return fail(stderr, err)
		}
		*project = dir
	}
	ctx, cancel := signalContext()
	defer cancel()
	report, err := newAPIClient(cf).Spending(ctx, *days, *project)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, report); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	for _, l := range tui.SpendingLines(report, termtext.Width(stdout)) {
		fmt.Fprintln(stdout, l)
	}
	return exitOK
}
