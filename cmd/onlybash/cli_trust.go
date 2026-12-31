package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/startedby"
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
	p := personAt(in, "No")
	dir, code := trustFolder(args, p, stdout, stderr)
	if dir != "" && code == exitOK && p != nil {
		askAboutImports(dir, true, p, stdout, stderr)
	}
	return code
}

// trustFolder is trustCommand without the question about imports, which
// comes next when dir is returned.
func trustFolder(args []string, in *person, stdout, stderr io.Writer) (folder string, code int) {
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
		err = errs.Errorf("too many arguments")
	}
	if err != nil {
		fmt.Fprintf(stderr, "onlybash trust: %v\n\n%s\n", err, trustUsage)
		return "", exitUsage
	}
	if notForAgent(stderr, append([]string{"trust"}, withoutHash(args)...)...) {
		return "", exitError
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	if st, err := os.Stat(dir); err != nil {
		return "", fail(stderr, err)
	} else if !st.IsDir() {
		return "", fail(stderr, errs.Errorf("%s is not a folder", dir))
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
	dialog := in.dialog(stdout) && *hash == "" && !q.Trusted
	if !dialog {
		showFolder(q, nil, stdout)
	}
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
		if askFolder(q, in, stdout, stderr) != folderYes {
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
	fmt.Fprint(w, termtext.Fold(w, fmt.Sprintf(format, args...)))
}

func showFolder(q *config.FolderQuestion, in words, w io.Writer) {
	lines := folderLines(q, in)
	if q.Repository {
		say(w, "%s\n", in.f("%q is a git repository you have not trusted yet.\nOnlyBash works with its files and runs git there. A repository's own git configuration can start programs.", q.Folder))
		if len(lines) > 0 {
			say(w, "%s\n", in.f("Its local settings turn on, unless git tracks the file:"))
		}
		for _, l := range lines {
			fmt.Fprintf(w, "  %s\n", l)
		}
		return
	}
	say(w, "%s\n", in.f("%q is not part of a git checkout, so its settings may not be yours.\n%q sets:", q.Folder, q.Path))
	for _, l := range lines {
		fmt.Fprintf(w, "  %s\n", l)
	}
}

// person is who answers, on a terminal or, in tests, from a text.
type person struct {
	*answers
	no string // what a no is called in the dialog, "" for the usual words
}

// personAt is the person at in, nil when that is nil.
func personAt(in io.Reader, no string) *person {
	if in == nil {
		return nil
	}
	return &person{answers: answersFrom(in), no: no}
}

// dialog reports whether p is asked with the dialog, drawn on w.
func (p *person) dialog(w io.Writer) bool {
	f, ok := termtext.File(w)
	return p != nil && p.tty != nil && ok && terminalFile(f) && canAskOnScreen(f)
}

// words are those of a question before the interface starts, or while it has
// made room for one. What a command such as onlybash trust writes around its
// question is in English.
func (p *person) words() words {
	if p == nil || p.tty == nil || p.no == "No" {
		return nil
	}
	return wordsFor(trustTexts)
}

// yesNo asks a question on a line, in the words of in, until the answer is
// one. An empty line, or the end of the input, decides nothing.
func (p *person) yesNo(in words, w io.Writer, question string) folderAnswer {
	p.early = in.f(typedEarly)
	for {
		line, err := p.ask(w, in.f(question)+" ")
		line = strings.ToLower(strings.TrimSpace(line))
		answer := in.yesNo(line)
		if answer != folderLater {
			return answer
		}
		if line == "" || err != nil || p.tty == nil {
			fmt.Fprintln(w)
			return folderLater
		}
		fmt.Fprintln(w, in.f("Please answer y or n, or press Enter to decide later."))
	}
}

// askFolder asks about a folder and records a yes or a no: with the dialog,
// or where that cannot be shown with a line under what showFolder wrote.
// Anything else decides nothing: it is asked again next time.
func askFolder(q *config.FolderQuestion, in *person, w, stderr io.Writer) folderAnswer {
	var answer folderAnswer
	words := in.words()
	quiet := false // a start goes on with the client's screen
	if in.dialog(w) {
		quiet = in.no == ""
		f, _ := termtext.File(w)
		var err error
		if answer, err = newTrustDialog(q, in.no, lipgloss.NewRenderer(f)).ask(in.tty, f); err != nil {
			fmt.Fprintln(stderr, "onlybash:", err)
			return folderLeave
		}
	} else {
		answer = askOnLine(q, in, w)
	}
	switch answer {
	case folderLeave:
		return answer
	case folderLater:
		if q.Repository {
			fmt.Fprintln(w, words.f("Not decided, so nothing was started."))
		} else {
			fmt.Fprintln(w, words.f("Not decided. These settings are ignored for now."))
		}
		return answer
	}
	if err := q.Answer(answer == folderYes); err != nil {
		fmt.Fprintln(stderr, "onlybash:", err)
		return folderLeave
	}
	switch {
	case answer == folderYes && quiet:
	case answer == folderYes:
		fmt.Fprintln(w, words.f("Trusted."))
	case q.Repository:
		fmt.Fprintln(w, words.f("Not trusted, so nothing was started."))
	default:
		fmt.Fprintln(w, words.f("These settings are ignored. To change that: %s", config.TrustCommand(q.Folder)))
	}
	return answer
}

// askOnLine is the question where no dialog can be shown.
func askOnLine(q *config.FolderQuestion, in *person, w io.Writer) folderAnswer {
	words := in.words()
	does := words.f("Yes uses these settings, no ignores them.")
	switch {
	case q.Repository && q.Session:
		does = words.f("Yes works here for this session, no starts nothing.")
	case q.Repository:
		does = words.f("Yes works here and does not ask again, no starts nothing.")
	}
	say(w, "\n%s\n", does)
	return in.yesNo(words, w, "Do you trust this folder? [y/n]")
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
	return mayStart(dir, background, personsInput(in), w)
}

// mayStart is askAbout with the person's answer from in; nil when nobody can
// be asked.
func mayStart(dir string, background bool, in io.Reader, w io.Writer) (ok bool, done func()) {
	p := personAt(in, "")
	if ok, done = mayStartIn(dir, background, p, w); ok && p != nil {
		if !askAboutImports(dir, false, p, w, w) {
			done()
			return false, func() {}
		}
	}
	return ok, done
}

// mayStartIn is mayStart without the question about imports.
func mayStartIn(dir string, background bool, in *person, w io.Writer) (ok bool, done func()) {
	done = func() {}
	q, err := config.AskAboutFolder(dir)
	if in != nil && err == nil && q != nil && !q.Trusted && !q.Refused && startedby.Agent() {
		in = nil // its answer would stay for good
	}
	switch {
	case q == nil:
		return true, done // an error is reported with the settings
	case err != nil:
		say(w, "onlybash: not started: %v\n", err)
		return false, done
	case q.Trusted || q.Refused:
		return true, done
	case q.Session && !q.Repository && background:
		return true, done // it would outlive the answer: the settings stay ignored
	case in == nil && !background && !q.Repository:
		return true, done // the warning says what is ignored
	case in == nil:
		say(w, "onlybash: not started: you have not trusted %q, and there is no terminal to ask on. %s\n", q.Folder, howToTrust(q))
		return false, done
	}
	if !in.dialog(w) {
		showFolder(q, in.words(), w)
	}
	answer := askFolder(q, in, w, w)
	if answer == folderLeave || q.Repository && answer != folderYes {
		return false, done
	}
	if answer == folderYes && q.Session && !q.Repository {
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
