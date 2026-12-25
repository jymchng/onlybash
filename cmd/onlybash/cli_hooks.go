package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() { subcommands["hooks"] = runHooks }

const hooksUsage = `Usage:
  onlybash hooks list [--json]     The hooks that apply to this folder, and which may run
  onlybash hooks approve [flags]   Show a settings file's hooks and ask whether they may run
  onlybash hooks deny [flags]      Refuse them; they stay quiet until they change
  onlybash hooks revoke [flags]    Forget the decision

Flags:
  --file NAME      settings.json (default) or settings.local.json, in this folder's .onlybash,
                   or the path of a skill or agent file with hooks in its header
  --user           your own ~/.onlybash/settings.json
  --hash HASH      approve without a prompt, only if the content still has this hash (see list)

A plugin's hooks are approved with the plugin (see onlybash plugin).
Any other hook runs only after you approved exactly its definition and the scripts it
names; an edit to either needs a new approval. Decisions are kept in
~/.onlybash/hook-approvals.json and count from the next run.`

// runHooks implements `onlybash hooks` (PRD-058).
func runHooks(args []string, stdout, stderr io.Writer) int {
	in := io.Reader(nil)
	if isTerminal(os.Stdin) {
		in = os.Stdin
	}
	return hooksCommand(args, in, stdout, stderr)
}

// hooksCommand is runHooks with the person's answers from in; nil when there
// is no terminal to ask on.
func hooksCommand(args []string, in io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"list"}
	}
	verb := args[0]
	switch verb {
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, hooksUsage)
		return exitOK
	case "ls":
		verb = "list"
	case "list", "approve", "deny", "revoke":
	default:
		fmt.Fprintf(stderr, "onlybash hooks: unknown command %q%s\n\n%s\n", verb, didYouMean("hooks", verb), hooksUsage)
		return exitUsage
	}
	fs := flag.NewFlagSet("hooks "+verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var file, hash string
	var user, asJSON bool
	if verb == "list" {
		fs.BoolVar(&asJSON, "json", false, "")
	} else {
		fs.StringVar(&file, "file", "", "")
		fs.BoolVar(&user, "user", false, "")
	}
	if verb == "approve" {
		fs.StringVar(&hash, "hash", "", "")
	}
	err := fs.Parse(args[1:])
	if err == flag.ErrHelp {
		fmt.Fprintln(stdout, hooksUsage)
		return exitOK
	}
	if err == nil && fs.NArg() > 0 {
		err = errs.Errorf("unexpected %q", fs.Arg(0))
	}
	if err == nil && user && file != "" {
		err = errs.Errorf("--user and --file name different files")
	}
	settings := file == "" || file == config.SettingsFile || file == config.LocalSettingsFile
	if err == nil && !settings && !strings.HasSuffix(file, ".md") {
		err = errs.Errorf("--file is %s, %s or a skill or agent file (.md)", config.SettingsFile, config.LocalSettingsFile)
	}
	if err != nil {
		fmt.Fprintf(stderr, "onlybash hooks %s: %v\n\n%s\n", verb, err, hooksUsage)
		return exitUsage
	}
	// Refusing hooks is the person's too: one may be there to stop the agent.
	if verb != "list" && notForAgent(stderr, append([]string{"hooks", verb}, withoutHash(args[1:])...)...) {
		return exitError
	}
	wd, err := os.Getwd()
	if err != nil {
		return fail(stderr, err)
	}
	set := hooks.LoadAll(wd)
	if verb == "list" {
		return hooksList(set, asJSON, stdout)
	}

	scope := config.ScopeProject
	switch {
	case user:
		scope = config.ScopeUser
	case file == config.LocalSettingsFile:
		scope = config.ScopeLocal
	}
	var src *hooks.Source
	for i := range set.Sources {
		if settings && set.Sources[i].Kind == "" && set.Sources[i].Scope == scope {
			src = &set.Sources[i]
		}
	}
	where := config.PermissionScopePath(wd, scope)
	if !settings {
		src, where = set.Find(file, wd), file
	}
	if src == nil {
		// With no flag, the one file that waits is the one meant.
		var waiting []string
		for _, s := range set.Sources {
			if s.Pending() {
				waiting = append(waiting, hooks.ApproveCommand(s))
			}
		}
		fmt.Fprintf(stderr, "onlybash hooks: no hooks in %s\n", termtext.Printable(where))
		if len(waiting) > 0 {
			fmt.Fprintf(stderr, "waiting for a decision: %s\n", strings.Join(waiting, ", "))
		}
		return exitError
	}

	switch verb {
	case "revoke":
		if err := hooks.Revoke(*src); err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintf(stdout, "Forgot the decision about the hooks in %s; they do not run.\n", src.Path)
		return exitOK
	case "deny":
		if err := hooks.Decide(*src, hooks.Denied); err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintf(stdout, "Denied the hooks in %s.\n", src.Path)
		return exitOK
	}

	fmt.Fprintln(stdout, strings.Join(hooks.Describe(*src), "\n"))
	if src.ApprovalHash == "" {
		fmt.Fprintln(stderr, "onlybash hooks: these hooks cannot be approved until the problem above is fixed")
		return exitError
	}
	switch {
	case hash != "":
		if hash != src.ApprovalHash {
			fmt.Fprintf(stderr, "onlybash hooks: not approved: the content's hash is %s, not %s\n", src.ApprovalHash, termtext.Printable(hash))
			return exitError
		}
	case in == nil:
		fmt.Fprintln(stderr, "onlybash hooks: not approved: there is no terminal to ask on; pass --hash with the hash above")
		return exitError
	default:
		fmt.Fprint(stdout, "\nLet these hooks run? [y/N] ")
		answer, _ := bufio.NewReader(in).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(stdout, "Not approved.")
			return exitError
		}
	}
	// src is what was shown: an edit made meanwhile is not approved with it.
	if err := hooks.Decide(*src, hooks.Approved); err != nil {
		return fail(stderr, err)
	}
	if src.Kind != "" && src.Scope == config.ScopeProject && !config.TrustedRepository(wd) {
		fmt.Fprintln(stdout, "Approved. They run once you trust the repository too: onlybash trust")
		return exitOK
	}
	fmt.Fprintln(stdout, "Approved. They run from the next turn on.")
	return exitOK
}

func hooksList(set *hooks.Set, asJSON bool, stdout io.Writer) int {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(set)
		return exitOK
	}
	if len(set.Sources) == 0 {
		fmt.Fprintln(stdout, "No hooks apply to this folder.")
	}
	for i, src := range set.Sources {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintln(stdout, strings.Join(hooks.Describe(src), "\n"))
		if src.Pending() && src.ApprovalHash != "" {
			fmt.Fprintf(stdout, "Decide: %s\n", hooks.ApproveCommand(src))
		}
	}
	for _, p := range set.Problems {
		fmt.Fprintf(stdout, "\nProblem: %s\n", termtext.Printable(p))
	}
	return exitOK
}

// hookProblems are the hooks here that would not run, one line each, for
// `onlybash config` and `doctor`. A denied file is the person's choice.
func hookProblems() []string {
	wd, err := os.Getwd()
	if err != nil {
		return nil
	}
	set := hooks.LoadAll(wd)
	var out []string
	for _, src := range set.Sources {
		if len(src.Handlers) == 0 && src.Scope != hooks.ScopePlugin {
			continue // the file does not parse: the settings check says so
		}
		if src.Status != hooks.StatusApproved && src.Status != hooks.StatusDenied {
			line := fmt.Sprintf("%s: hooks %s", src.Path, src.Status.StatusText())
			if src.Error != "" {
				line += " (" + src.Error + ")"
			}
			out = append(out, termtext.Printable(line))
		}
		for _, h := range src.Handlers {
			if h.State != "" {
				out = append(out, termtext.Printable(fmt.Sprintf("%s: %s hook is %s: %s", src.Path, h.Event, h.State, h.Problem)))
			}
		}
	}
	for _, p := range set.Problems {
		out = append(out, termtext.Printable(p))
	}
	return out
}
