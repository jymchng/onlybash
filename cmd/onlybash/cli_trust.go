package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
)

func init() { subcommands["trust"] = runTrust }

const trustUsage = `Usage:
  onlybash trust [FOLDER]            Show what a folder's own settings set, and ask whether to trust it
  onlybash trust --hash HASH [FOLDER]  Trust it without a prompt, only if the settings still have this hash
  onlybash trust --revoke [FOLDER]   Forget the answer

Without FOLDER, it is about this folder. It concerns .onlybash/settings.local.json in
a folder that is not a git checkout, which may have come out of an archive. Until
you trust the folder, OnlyBash ignores what that file could do harm with, such as
commands, MCP servers, environment variables and allow rules. If those settings
change, you are asked again. Answers are kept in ~/.onlybash/folder-trust.json.`

// runTrust implements `onlybash trust` (PRD-070).
func runTrust(args []string, stdout, stderr io.Writer) int {
	in := io.Reader(nil)
	if isTerminal(os.Stdin) {
		in = os.Stdin
	}
	return trustCommand(args, in, stdout, stderr)
}

// trustCommand is runTrust with the person's answer from in; nil when there
// is no terminal to ask on.
func trustCommand(args []string, in io.Reader, stdout, stderr io.Writer) int {
	if wantsHelp(args) {
		fmt.Fprintln(stdout, trustUsage)
		return exitOK
	}
	fs := flag.NewFlagSet("trust", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	hash := fs.String("hash", "", "")
	revoke := fs.Bool("revoke", false, "")
	err := fs.Parse(args)
	if err == nil && (fs.NArg() > 1 || *revoke && *hash != "") {
		err = fmt.Errorf("too many arguments")
	}
	if err != nil {
		fmt.Fprintf(stderr, "onlybash trust: %v\n\n%s\n", err, trustUsage)
		return exitUsage
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	if st, err := os.Stat(dir); err != nil {
		return fail(stderr, err)
	} else if !st.IsDir() {
		return fail(stderr, fmt.Errorf("%s is not a folder", dir))
	}
	if *revoke {
		if err := config.ForgetFolder(dir); err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintln(stdout, "Forgot the answer about this folder.")
		return exitOK
	}
	q, err := config.AskAboutFolder(dir)
	if err != nil {
		return fail(stderr, err)
	}
	if q == nil {
		fmt.Fprintln(stdout, "Nothing to decide: this folder has no settings.local.json that needs your trust.")
		return exitOK
	}
	showFolder(q, stdout)
	switch {
	case *hash != "":
		if *hash != q.Hash {
			fmt.Fprintf(stderr, "onlybash trust: not trusted: the hash of these settings is %s\n", q.Hash)
			return exitError
		}
	case q.Trusted:
		fmt.Fprintln(stdout, "You trust this folder already.")
		return exitOK
	case in == nil:
		fmt.Fprintf(stderr, "onlybash trust: not trusted: there is no terminal to ask on; to trust exactly these settings, add --hash %s\n", q.Hash)
		return exitError
	default:
		if !askFolder(q, in, stdout, stderr) {
			return exitError
		}
		fmt.Fprintln(stdout, "A daemon that is already running takes them over with: onlybash restart")
		return exitOK
	}
	if err := q.Answer(true); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintln(stdout, "Trusted.")
	return exitOK
}

func showFolder(q *config.FolderQuestion, w io.Writer) {
	fmt.Fprintf(w, "%q is not part of a git checkout, so its settings may not be yours.\n%q sets:\n", q.Folder, q.Path)
	for _, l := range q.Lines {
		fmt.Fprintf(w, "  %s\n", l)
	}
}

// askFolder asks the question showFolder introduced and records a yes or a
// no. Anything else decides nothing: it is asked again next time.
func askFolder(q *config.FolderQuestion, in io.Reader, w, stderr io.Writer) bool {
	fmt.Fprint(w, "\nDo you trust this folder? Yes uses these settings, no ignores them. [y/n] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	yes := false
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		yes = true
	case "n", "no":
	default:
		fmt.Fprintln(w, "\nNot decided. These settings are ignored for now.")
		return false
	}
	if err := q.Answer(yes); err != nil {
		fmt.Fprintln(stderr, "onlybash:", err)
		return false
	}
	if yes {
		fmt.Fprintln(w, "Trusted.")
	} else {
		fmt.Fprintf(w, "These settings are ignored. To change that: %s\n", config.TrustCommand(q.Folder))
	}
	return yes
}

// opensTUI reports whether args start the terminal client for a person, as
// far as can be told before the flags are parsed.
func opensTUI(args []string) bool {
	if len(args) > 0 && managementInvocation(args) {
		switch args[0] {
		case "chat", "agents", "attach":
		default:
			return false
		}
	}
	for _, a := range args {
		name, value, _ := strings.Cut(a, "=")
		switch name {
		case "--":
			return true
		case "-p", "--print", "-print", "--bg", "-bg", "--background", "-background", "--json", "-json", "-h", "-help", "--help":
			if value != "false" {
				return false
			}
		}
	}
	return true
}

// askOnceAboutFolder asks about this folder before the TUI starts. That is
// before any of its settings are read, so a yes counts for this start.
func askOnceAboutFolder(in io.Reader, w io.Writer) {
	q, err := config.AskAboutFolder(".")
	if err != nil || q == nil || q.Trusted || q.Refused {
		return // an error is reported with the settings, or by the warning
	}
	showFolder(q, w)
	askFolder(q, in, w, w)
}
