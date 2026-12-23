package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() { subcommands["trust"] = runTrust }

const trustUsage = `Usage:
  onlybash trust [FOLDER]            Show what a folder's own settings set, and ask whether to trust it
  onlybash trust --hash HASH [FOLDER]  Trust it without a prompt, only if the settings still have this hash
  onlybash trust --revoke [FOLDER]   Forget the answers

Without FOLDER, it is about this folder. In a git checkout the answer is about the
whole repository, with its worktrees and without repositories nested in it, and is
asked for once: until then no session starts there in the terminal client or with
--bg. Outside git it is about .onlybash/settings.local.json, which may have come out
of an archive. Until you trust the folder, OnlyBash ignores what that file could do
harm with, such as commands, MCP servers, environment variables and allow rules. If
those settings change, you are asked again.

If CLAUDE.md or another instruction file imports files from outside the folder with
@path, you are then asked once whether to load them for this project. Answers are kept in
~/.onlybash/folder-trust.json; about your home folder none is kept.`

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
	var lines *bufio.Reader
	if in != nil {
		lines = bufio.NewReader(in)
		in = lines
	}
	dir, code := trustFolder(args, in, stdout, stderr)
	if dir != "" && code == exitOK && lines != nil {
		askAboutImports(dir, true, lines, stdout, stderr)
	}
	return code
}

// trustFolder is trustCommand without the question about imports, which
// comes next when dir is returned.
func trustFolder(args []string, in io.Reader, stdout, stderr io.Writer) (folder string, code int) {
	if wantsHelp(args) {
		fmt.Fprintln(stdout, trustUsage)
		return "", exitOK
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
		return "", exitUsage
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	if st, err := os.Stat(dir); err != nil {
		return "", fail(stderr, err)
	} else if !st.IsDir() {
		return "", fail(stderr, fmt.Errorf("%s is not a folder", dir))
	}
	if *revoke {
		if err := config.ForgetFolder(dir); err != nil {
			return "", fail(stderr, err)
		}
		fmt.Fprintln(stdout, "Forgot the answer about this folder.")
		return "", exitOK
	}
	q, err := config.AskAboutFolder(dir)
	if err != nil {
		return "", fail(stderr, err)
	}
	if q == nil {
		if config.TrustedRepository(dir) {
			fmt.Fprintln(stdout, "You trust this git repository already.")
			return dir, exitOK
		}
		fmt.Fprintln(stdout, "Nothing to decide: this folder has no settings.local.json that needs your trust.")
		return dir, exitOK
	}
	if q.Session && !q.Trusted {
		fmt.Fprintln(stderr, "onlybash trust: nothing to keep.", howToTrust(q))
		return "", exitError
	}
	showFolder(q, stdout)
	switch {
	case *hash != "":
		if *hash != q.Hash {
			fmt.Fprintf(stderr, "onlybash trust: not trusted: the hash of these settings is %s\n", q.Hash)
			return "", exitError
		}
	case q.Trusted:
		fmt.Fprintln(stdout, "You trust this folder already.")
		return dir, exitOK
	case in == nil:
		fmt.Fprintf(stderr, "onlybash trust: not trusted: there is no terminal to ask on; to trust exactly these settings, add --hash %s\n", q.Hash)
		return "", exitError
	default:
		if !askFolder(q, in, stdout, stderr) {
			return "", exitError
		}
		fmt.Fprintln(stdout, "A daemon that is already running takes them over with: onlybash restart")
		return dir, exitOK
	}
	if err := q.Answer(true); err != nil {
		return "", fail(stderr, err)
	}
	fmt.Fprintln(stdout, "Trusted.")
	return "", exitOK
}

// say writes a text of ours. A terminal would break its lines anywhere, so
// there they are broken between words. It is not for what a folder sets, whose
// lines must not look like ours, nor for a command to copy.
func say(w io.Writer, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if f, ok := termtext.File(w); ok {
		if width, _, err := term.GetSize(f.Fd()); err == nil && width > 0 {
			text = ansi.Wordwrap(text, width, "")
		}
	}
	fmt.Fprint(w, text)
}

func showFolder(q *config.FolderQuestion, w io.Writer) {
	if q.Repository {
		say(w, "%q is a git repository you have not trusted yet.\nOnlyBash works with its files and runs git there. A repository's own git configuration can start programs.\n", q.Folder)
		if len(q.Lines) > 0 {
			fmt.Fprintln(w, "Its local settings turn on, unless git tracks the file:")
		}
		for _, l := range q.Lines {
			fmt.Fprintf(w, "  %s\n", l)
		}
		return
	}
	say(w, "%q is not part of a git checkout, so its settings may not be yours.\n%q sets:\n", q.Folder, q.Path)
	for _, l := range q.Lines {
		fmt.Fprintf(w, "  %s\n", l)
	}
}

// askFolder asks the question showFolder introduced and records a yes or a
// no. Anything else decides nothing: it is asked again next time.
func askFolder(q *config.FolderQuestion, in io.Reader, w, stderr io.Writer) bool {
	does := "Yes uses these settings, no ignores them."
	if q.Repository {
		does = "Yes works here and does not ask again, no starts nothing."
	}
	if q.Session {
		does = strings.Replace(does, "and does not ask again", "for this session", 1)
	}
	say(w, "\n%s\nDo you trust this folder? [y/n] ", does)
	line, _ := bufio.NewReader(in).ReadString('\n')
	yes := false
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		yes = true
	case "n", "no":
	default:
		if q.Repository {
			fmt.Fprintln(w, "\nNot decided, so nothing was started.")
			return false
		}
		fmt.Fprintln(w, "\nNot decided. These settings are ignored for now.")
		return false
	}
	if err := q.Answer(yes); err != nil {
		fmt.Fprintln(stderr, "onlybash:", err)
		return false
	}
	if yes {
		fmt.Fprintln(w, "Trusted.")
	} else if q.Repository {
		fmt.Fprintln(w, "Not trusted, so nothing was started.")
	} else {
		fmt.Fprintf(w, "These settings are ignored. To change that: %s\n", config.TrustCommand(q.Folder))
	}
	return yes
}

// startKind is how a command line starts a session in this folder.
type startKind int

const (
	startsNothing    startKind = iota // or a run without a person, such as -p
	startsClient                      // the terminal client
	startsBackground                  // --bg
)

// startOf says which kind args are, as far as can be told before the flags
// are parsed.
func startOf(args []string) startKind {
	if len(args) > 0 && managementInvocation(args) {
		switch args[0] {
		case "chat", "agents", "attach":
		default:
			return startsNothing
		}
	}
	kind, jsonOut := startsClient, false
	for _, a := range args {
		if a == "--" {
			break
		}
		name, value, given := strings.Cut(a, "=")
		if on, err := strconv.ParseBool(value); given && err == nil && !on {
			continue
		}
		switch name {
		case "-p", "--print", "-print", "-h", "-help", "--help":
			return startsNothing
		case "--bg", "-bg", "--background", "-background":
			kind = startsBackground
		case "--json", "-json":
			jsonOut = true
		}
	}
	if jsonOut && kind == startsClient {
		return startsNothing
	}
	return kind
}

// askBeforeStart asks about this folder before a session starts in it. That
// is before any of its settings are read and before git runs in it. ok is
// false when nothing may start; done is to be called when the session ends.
func askBeforeStart(args []string, stdout, stderr io.Writer) (ok bool, done func()) {
	kind := startOf(args)
	if kind == startsNothing || kind == startsClient && !onTerminal(stdout) {
		return true, func() {}
	}
	return askAbout(".", kind == startsBackground, stdout, stderr)
}

// askAbout is askBeforeStart for dir, on the terminal if there is one.
func askAbout(dir string, background bool, stdout, stderr io.Writer) (ok bool, done func()) {
	w := stderr
	if !onTerminal(stderr) {
		w = stdout // 2>file: the question is still to be seen
	}
	in := io.Reader(nil)
	if onTerminal(w) && terminalFile(os.Stdin) {
		in = os.Stdin
	} else {
		w = stderr
	}
	return mayStart(dir, background, in, w)
}

// mayStart is askAbout with the person's answer from in; nil when nobody can
// be asked.
func mayStart(dir string, background bool, in io.Reader, w io.Writer) (ok bool, done func()) {
	if in == nil {
		return mayStartIn(dir, background, nil, w)
	}
	lines := bufio.NewReader(in)
	if ok, done = mayStartIn(dir, background, lines, w); ok {
		askAboutImports(dir, false, lines, w, w)
	}
	return ok, done
}

// mayStartIn is mayStart without the question about imports.
func mayStartIn(dir string, background bool, in io.Reader, w io.Writer) (ok bool, done func()) {
	done = func() {}
	q, err := config.AskAboutFolder(dir)
	switch {
	case q == nil:
		return true, done // an error is reported with the settings
	case err != nil:
		fmt.Fprintln(w, "onlybash: not started:", err)
		return false, done
	case q.Trusted || q.Refused:
		return true, done
	case q.Session && !q.Repository && background:
		return true, done // it would outlive the answer: the settings stay ignored
	case in == nil && !background && !q.Repository:
		return true, done // the warning says what is ignored
	case in == nil:
		fmt.Fprintf(w, "onlybash: not started: you have not trusted %q, and there is no terminal to ask on. %s\n", q.Folder, howToTrust(q))
		return false, done
	}
	showFolder(q, w)
	yes := askFolder(q, in, w, w)
	if q.Repository && !yes {
		return false, done
	}
	if yes && q.Session && !q.Repository {
		done = func() {
			if err := config.ForgetFolder(dir); err != nil {
				fmt.Fprintln(w, "onlybash:", err)
			}
		}
	}
	return true, done
}

func howToTrust(q *config.FolderQuestion) string {
	if q.Session {
		return "Your home folder is trusted for one session at a time: start OnlyBash in a terminal, or in another folder"
	}
	return "To look at it and trust it, run: " + config.TrustCommand(q.Folder)
}
