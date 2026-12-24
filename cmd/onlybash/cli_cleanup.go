package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() { subcommands["cleanup"] = runCleanup }

// runCleanup implements `onlybash cleanup --dry-run`: which conversations
// the setting cleanupPeriodDays deletes. The daemon does it by itself; this
// command never deletes.
func runCleanup(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash cleanup --dry-run [--json]", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	dry := fs.Bool("dry-run", false, "list the conversations that would be deleted")
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 || !*dry {
		return usageError(stderr, "cleanup only lists: onlybash cleanup --dry-run. The daemon deletes by itself, once a day, when cleanupPeriodDays is set")
	}
	ctx, cancel := signalContext()
	defer cancel()
	plan, err := newAPIClient(cf).CleanupPlan(ctx)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, plan); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	printCleanup(stdout, plan)
	return exitOK
}

func printCleanup(w io.Writer, p *core.CleanupPlan) {
	if p.Days == 0 {
		if p.Waiting != "" {
			fmt.Fprintf(w, "Nothing is deleted: %s\n", p.Waiting)
			return
		}
		fmt.Fprintln(w, "Nothing is ever deleted: cleanupPeriodDays is not set.\nTo delete conversations not used for 30 days: onlybash config set cleanupPeriodDays 30")
		return
	}
	if p.Before.IsZero() {
		fmt.Fprintf(w, "cleanupPeriodDays is %d. Nothing is deleted now: %s\n", p.Days, p.Waiting)
		return
	}
	fmt.Fprintf(w, "cleanupPeriodDays is %d: what was last used before %s is deleted, once a day.\n", p.Days, p.Before.Local().Format("2006-01-02 15:04"))
	if p.Waiting != "" {
		fmt.Fprintf(w, "Not yet: %s.\n", p.Waiting)
	}
	row := func(s core.CleanupSession) {
		fmt.Fprintf(w, "  %s  %s  %s\n", s.LastUsed.Local().Format("2006-01-02"), s.ID, termtext.Printable(s.Name))
	}
	fmt.Fprintf(w, "\nTo delete: %d %s, %d typed %s\n", len(p.Sessions), plural(len(p.Sessions), "conversation", "conversations"), p.Prompts, plural(p.Prompts, "prompt", "prompts"))
	for _, s := range p.Sessions {
		row(s)
	}
	if len(p.Kept) == 0 {
		return
	}
	fmt.Fprintf(w, "\nAs old, but kept: %d\n", len(p.Kept))
	for _, s := range p.Kept {
		row(s)
		fmt.Fprintf(w, "              %s\n", s.Reason)
	}
}
