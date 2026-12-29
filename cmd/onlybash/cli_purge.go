package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/startedby"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() { subcommands["purge"] = runPurge }

// Tests replace these: whether a person can answer, and the daemon.
var (
	purgeTerminal = func() bool { return isTerminal(os.Stdin) && (isTerminal(os.Stdout) || isTerminal(os.Stderr)) }
	purgeClient   = func() *client.Client { return newAPIClient(commonFlags{}) }
)

func runPurge(args []string, stdout, stderr io.Writer) int {
	return purge(args, os.Stdin, stdout, stderr)
}

// purge implements `onlybash purge [PATH]`, as Claude Code's `claude purge`: it
// shows what OnlyBash keeps about a project on this computer, or about every
// one, asks, and has the daemon delete exactly that. Without a path a person
// picks the project.
func purge(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash purge [PATH|--all] [--dry-run] [-y|--yes] [-i|--interactive] [--json]", flag.ContinueOnError)
	var all, dry, yes, each, asJSON bool
	fs.BoolVar(&all, "all", false, "every project, instead of PATH")
	fs.BoolVar(&dry, "dry-run", false, "only list what would be deleted")
	fs.BoolVar(&yes, "yes", false, "delete without asking, for scripts")
	fs.BoolVar(&yes, "y", false, "same as --yes")
	fs.BoolVar(&each, "interactive", false, "ask about each item")
	fs.BoolVar(&each, "i", false, "same as --interactive")
	fs.BoolVar(&asJSON, "json", false, "emit machine-readable JSON (with --dry-run or --yes)")
	var paths []string
	for rest := args; ; { // the options may follow the path
		code, ok, left := parseFlags(fs, rest, stderr)
		if !ok {
			return code
		}
		if len(left) == 0 {
			break
		}
		paths, rest = append(paths, left[0]), left[1:]
	}
	pick := len(paths) == 0 && !all && !yes && !asJSON && purgeTerminal()
	switch {
	case all && len(paths) > 0:
		return usageError(stderr, "--all is every project: leave out the folder")
	case !all && !pick && (len(paths) != 1 || paths[0] == ""):
		return usageError(stderr, "purge takes one folder: onlybash purge PATH, or --all for every project. Try --dry-run first")
	case each && (yes || dry):
		return usageError(stderr, "--interactive asks about each item: leave out --yes and --dry-run")
	case asJSON && !yes && !dry:
		return usageError(stderr, "--json needs --dry-run or --yes")
	}
	if !dry && startedby.Agent() {
		defer hintRestart(stderr)
		return fail(stderr, errs.Errorf("nothing is deleted: run this yourself in a terminal of your own. In a command that OnlyBash runs, purge only lists (--dry-run)"))
	}
	path, shown := core.EveryProject, "every project"
	ctx, cancel := signalContext()
	defer cancel()
	c := purgeClient()
	in := bufio.NewReader(stdin)
	// What a person has to answer is not sent into a pipe or a file.
	talk := stdout
	if !dry && !yes && isStdout(stdout) && !isTerminal(os.Stdout) {
		talk = stderr
	}
	if pick {
		every, err := c.PurgePlan(ctx, path)
		if err != nil {
			return fail(stderr, err)
		}
		if path = pickProject(in, talk, every); path == "" {
			return exitError
		}
	} else if !all {
		var err error
		if path, err = filepath.Abs(paths[0]); err != nil {
			return fail(stderr, err)
		}
	}
	plan, err := c.PurgePlan(ctx, path)
	if err != nil {
		return fail(stderr, err)
	}
	if dry && asJSON {
		if err := emitJSON(stdout, plan); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if !all {
		shown = termtext.Printable(plan.Path)
	}
	if len(plan.Items) == 0 && len(plan.Running) == 0 {
		say(stderr, "onlybash: nothing is kept about %s\n", shown)
		return exitError
	}
	if !asJSON {
		printPurge(talk, plan, shown)
	}
	if len(plan.Running) > 0 {
		say(stderr, "\nNothing is deleted while a session of it runs or is open:\n")
		for _, x := range plan.Running {
			say(stderr, "  %s  %s\n              %s\n", x.ID, termtext.Printable(x.What), x.Problem)
		}
		say(stderr, "Close its terminal, or stop it: onlybash stop ID\n")
		if dry {
			return exitOK
		}
		return exitError
	}
	if dry {
		fmt.Fprintf(stdout, "\nDry run: %s would be deleted.\n", countItems(goes(plan.Items)))
		return exitOK
	}
	if len(goes(plan.Items)) == 0 {
		say(stderr, "\nNothing was deleted: see above what to delete by hand.\n")
		return exitError
	}
	if !yes && !purgeTerminal() {
		say(stderr, "\nonlybash: nothing was deleted: nobody can answer here. In a script add --yes.\n")
		return exitError
	}
	ids := []string{}
	fmt.Fprintln(talk)
	for _, x := range plan.Items {
		// What cannot be deleted is asked for too, to be named at the end.
		if !each || x.Problem != "" || agreed(in, talk, "Delete "+purgeLine(x)+"?") {
			ids = append(ids, x.ID)
		}
	}
	if !yes && !each && !agreed(in, talk, "Delete "+countItems(goes(plan.Items))+" for "+shown+" from this computer? This can't be undone.") {
		ids = nil
	}
	if !slices.ContainsFunc(goes(plan.Items), func(x core.PurgeItem) bool { return slices.Contains(ids, x.ID) }) {
		fmt.Fprintln(talk, "Nothing was deleted.")
		return exitError
	}
	return purgeNow(ctx, c, path, ids, asJSON, stdout, stderr)
}

func purgeNow(ctx context.Context, c *client.Client, path string, ids []string, asJSON bool, stdout, stderr io.Writer) int {
	done, err := c.Purge(ctx, path, ids)
	if err != nil {
		return fail(stderr, err)
	}
	gone := goes(done.Items)
	if asJSON {
		err = emitJSON(stdout, done)
	} else {
		_, err = fmt.Fprintf(stdout, "Deleted %s.\n", countItems(gone))
	}
	if err != nil {
		return fail(stderr, err)
	}
	for _, s := range done.Stays {
		say(stderr, "%s\n", termtext.Printable(s))
	}
	if len(gone) == len(done.Items) {
		return exitOK
	}
	say(stderr, "Couldn't delete:\n")
	for _, x := range done.Items {
		if x.Problem != "" {
			say(stderr, "  %s\n    %s\n", purgeLine(x), termtext.Printable(x.Problem))
		}
	}
	return exitError
}

// goes are the items without a problem.
func goes(items []core.PurgeItem) (out []core.PurgeItem) {
	for _, x := range items {
		if x.Problem == "" {
			out = append(out, x)
		}
	}
	return out
}

func countItems(items []core.PurgeItem) string {
	if len(items) == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", len(items))
}

// agreed asks; only y deletes.
func agreed(in *bufio.Reader, w io.Writer, question string) bool {
	fmt.Fprint(w, question+" [y/N] ")
	line, err := in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(w)
	}
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes"
}

func purgeLine(x core.PurgeItem) string {
	switch x.Kind {
	case "conversation":
		return "conversation " + x.ID + "  " + termtext.Printable(x.What)
	case "memory":
		return "auto memory " + termtext.Printable(x.What)
	}
	return termtext.Printable(x.What)
}

// pickProject has a person choose among the folders with conversations, the one
// used last first; "" for none.
func pickProject(in *bufio.Reader, w io.Writer, every *core.PurgePlan) string {
	const most = 30
	type project struct {
		dir  string
		n    int
		last time.Time
	}
	var all []*project
	byDir := map[string]*project{}
	for _, x := range every.Items {
		if x.Kind != "conversation" || x.Dir == "" {
			continue
		}
		p := byDir[x.Dir]
		if p == nil {
			p = &project{dir: x.Dir}
			byDir[x.Dir], all = p, append(all, p)
		}
		p.n++
		if x.LastUsed.After(p.last) {
			p.last = x.LastUsed
		}
	}
	if len(all) == 0 {
		fmt.Fprintln(w, "No project has a conversation here. Name a folder, or use --all.")
		return ""
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].last.After(all[j].last) })
	fmt.Fprintln(w, "Projects with conversations on this computer:")
	for i, p := range all[:min(len(all), most)] {
		many := "conversations"
		if p.n == 1 {
			many = "conversation"
		}
		fmt.Fprintf(w, "  %2d  %s  %s  (%d %s)\n", i+1, p.last.Local().Format("2006-01-02"), termtext.Printable(p.dir), p.n, many)
	}
	if len(all) > most {
		fmt.Fprintf(w, "      and %d more: onlybash purge PATH\n", len(all)-most)
	}
	fmt.Fprint(w, "Which one? Its number shows what goes, before anything is deleted; Enter for none: ")
	line, err := in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(w)
	}
	if line = strings.TrimSpace(line); line == "" {
		fmt.Fprintln(w, "Nothing was deleted.")
		return ""
	}
	n, err := strconv.Atoi(line)
	if err != nil || n < 1 || n > min(len(all), most) {
		fmt.Fprintln(w, "Nothing was deleted: that is not a number of the list.")
		return ""
	}
	return all[n-1].dir
}

func printPurge(w io.Writer, p *core.PurgePlan, about string) {
	fmt.Fprintf(w, "Purge plan for %s:\n", about)
	n, rows, others := 0, "", ""
	for _, x := range p.Items {
		more := ""
		if x.Dir != "" {
			more = "              in " + termtext.Printable(x.Dir) + "\n"
		}
		if x.Problem != "" {
			more += "              cannot be deleted: " + termtext.Printable(x.Problem) + "\n"
		}
		switch x.Kind {
		case "conversation":
			n++
			rows += "  " + x.LastUsed.Local().Format("2006-01-02") + "  " + x.ID + "  " + termtext.Printable(x.What) + "\n" + more
		case "memory":
			others += "  dir: " + termtext.Printable(x.What) + "\n              auto memory\n" + more
		default:
			others += "  " + x.ID + ": " + termtext.Printable(x.What) + "\n" + more
		}
	}
	if n > 0 {
		fmt.Fprintf(w, "\nConversations, with snapshots, logs and task lists: %d\n%s", n, rows)
	}
	if others != "" {
		fmt.Fprintf(w, "\nFrom OnlyBash's folder:\n%s", others)
	}
	fmt.Fprintln(w, "\nStays:\n  The project's own files.")
	for _, s := range p.Stays {
		fmt.Fprintln(w, "  "+termtext.Printable(s))
	}
}
