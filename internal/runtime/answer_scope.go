package runtime

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// This file decides what "don't ask again for `rg` commands" stands for
// (card #347): what the name says, not an option that runs a program, writes
// a file or is unknown. A line with one is asked about by itself, and the
// answer is for exactly that line.

const (
	// runners run the command in their arguments. No rule with * covers the
	// first four, as in Claude Code. Those in wrappers are kept with what
	// they run: timeout make.
	ruleRunners = " watch setsid ionice flock "
	runners     = ruleRunners + "sudo doas exec eval "
)

// leadingOptions may stand before a subcommand: those that take a folder or a
// name, and after the bar those that take nothing.
var leadingOptions = map[string]string{
	"git": " -C | --no-pager -P --no-optional-locks ", "go": " -C |", "npm": " --prefix | --silent -s ", "pnpm": " -C --dir | --silent -s ",
	"yarn": " --cwd | --silent -s ", "kubectl": " -n --namespace |",
}

// inVariable is a word that is one variable, or a path in one. $_ is not: it
// is the last word of the command before.
var inVariable = lazyregexp.New(`^\$([A-Za-z][A-Za-z0-9_]*|\{[A-Za-z][A-Za-z0-9_]*\})(/[^{}$]*)?$`)

// hidesOption is a word that the shell may turn into an option: braces, an
// escape, $_ and the like, or a variable, maybe empty, with a - behind it.
var hidesOption = lazyregexp.New(`^([{\\]|\$[^A-Za-z{]|\$(\w+|\{\w+\})[-{]|\$\{\w+[^\w}])`)

// commandArguments are a command's program, by its plain name, and arguments.
func commandArguments(cmd string) (program string, args []argument, ok bool) {
	_, f, _ := splitAssignments(cmd)
	if len(f) == 0 {
		return "", nil, false
	}
	args, ok = readArguments(joinLines(cmd))
	before := len(shellFields(cmd)) - len(f) // variables
	if !ok || len(args) <= before {
		return programName(f[0]), nil, false
	}
	return programName(args[before].text), args[before+1:], true
}

// programName is a program without its folder and what systems add to it.
func programName(word string) string {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(word)), ".exe")
	if gnu, ok := strings.CutPrefix(name, "g"); ok && readOnlyPrograms[gnu] {
		return gnu // gsed, gfind
	}
	return name
}

// sessionPrefix is the kind of command an answer for this one covers. exact
// is set when only the line itself will do; prefix is empty then, and for a
// word of the shell's grammar, whose answer would cover whatever follows it.
func sessionPrefix(cmd string) (prefix string, exact bool) {
	p := commandPrefix(cmd)
	if p == "" || grammarWords[p] || strings.HasPrefix(p, "(") {
		return "", false
	}
	program, args, ok := commandArguments(cmd)
	if _, wraps := wrappers[program]; wraps {
		if program == "command" && len(args) > 0 && (args[0].text == "-v" || args[0].text == "-V") {
			return p + " " + args[0].text, false // it only looks for programs
		}
		inner := readCommands(cmd)
		if !ok || len(inner) != 1 || len(inner[0].words) == 0 {
			return "", true
		}
		name := programName(inner[0].words[0].text)
		// xargs adds words, which could be options.
		if name == program || program == "xargs" && readOnlyPrograms[name] && !strings.Contains(harmlessPrograms, " "+name+" ") {
			return "", true
		}
		of, exact := sessionPrefix(inner[0].text)
		if of == "" || exact {
			return "", true
		}
		return p + " " + of, false
	}
	if c := readCommands(cmd); len(c) == 1 && len(c[0].words) > 0 && runsInput(program, c[0].words[1:]) {
		// What it runs is not in the line: nothing can be answered for later,
		// but for a text that is there.
		return "", c[0].input != nil
	}
	switch {
	case strings.Contains(runners, " "+program+" "):
		return "", true
	case !readOnlyPrograms[program] && program != "tar" && !twoWord[program]:
		return p, false
	case !ok:
		return "", true
	}
	if twoWord[program] && len(args) > 0 && (args[0].open || strings.HasPrefix(args[0].text, "-")) {
		// git -C web status is kept as written, up to the subcommand.
		values, flags, _ := strings.Cut(leadingOptions[program], "|")
		for len(args) > 0 && (args[0].open || strings.HasPrefix(args[0].text, "-")) {
			switch opt := " " + args[0].text + " "; {
			case args[0].open:
				return "", true
			case strings.Contains(flags, opt):
				p, args = p+" "+args[0].text, args[1:]
			case strings.Contains(values, opt) && len(args) > 1 && plainFolder.MatchString(args[1].text):
				p, args = p+" "+args[0].text+" "+args[1].text, args[2:]
			default:
				return "", true
			}
		}
		if len(args) == 0 || !subcommand.MatchString(args[0].text) {
			return "", true
		}
		p += " " + args[0].text
	}
	if doesMore(program, args) {
		return "", true
	}
	return p, false
}

// onlyReads reports whether a kind of command is one that reads, so that an
// answer for it does not cover all it can do.
func onlyReads(prefix string) bool {
	words := strings.Fields(prefix)
	for i, w := range words {
		if program := programName(w); twoWord[program] {
			sub := program + " " + words[len(words)-1]
			_, ok := optionsOf(sub)
			return ok && !strings.Contains(" git branch git tag git remote git worktree ", " "+sub+" ")
		} else if readOnlyPrograms[program] && i == len(words)-1 {
			return !strings.Contains(harmlessPrograms, " "+program+" ")
		}
	}
	return false
}

// doesMore reports whether the arguments make a program do more than its
// name, or its subcommand's, says.
func doesMore(program string, args []argument) bool {
	args = slices.Clone(args)
	for i, a := range args {
		if a.open && inVariable.MatchString(a.text) {
			args[i] = argument{text: "./x", expands: true} // the file in "$F"
		}
	}
	sub := ""
	if twoWord[program] && len(args) > 0 {
		sub = args[0].text
	}
	switch program {
	case "tar":
		return tarRuns(args)
	case "git":
		switch sub {
		case "branch", "tag", "remote", "worktree":
			return false // changing the repository is what they are for
		case "status", "rev-parse", "ls-files", "describe", "ls-tree":
		default:
			if _, reads := optionsOf("git " + sub); !reads {
				return runsAnything()["git"][sub] || remoteRuns(sub, args)
			}
		}
	case "go":
		if _, reads := optionsOf("go " + sub); !reads {
			return hasOption(args, true, "exec", "toolexec", "vettool")
		}
	default:
		if !readOnlyPrograms[program] {
			return false
		}
	}
	return !readOnlyArguments(program, args)
}

// remoteRuns reports the options of git that name the program for the other
// side, which runs here when that is a folder.
func remoteRuns(sub string, args []argument) bool {
	return strings.Contains(" fetch pull push ls-remote archive ", " "+sub+" ") && hasOption(args, false, "upload-pack", "receive-pack", "exec")
}

// hasOption reports one of the long options, shortened as programs allow it
// unless whole is set, or a word that the shell may turn into one.
func hasOption(args []argument, whole bool, names ...string) bool {
	for _, a := range args {
		if a.open && hidesOption.MatchString(a.text) {
			return true
		}
		if !strings.HasPrefix(a.text, "-") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a.text, "-"), "=")
		if strings.ContainsAny(name, "{$\\*?[") {
			return true
		}
		if name != "" && slices.ContainsFunc(names, func(n string) bool {
			return n == name || !whole && strings.HasPrefix(a.text, "--") && strings.HasPrefix(n, name)
		}) {
			return true
		}
	}
	return false
}

// tarRuns reports the options of tar that name a program.
func tarRuns(args []argument) bool {
	if hasOption(args, false, "to-command", "checkpoint-action", "use-compress-program", "rsh-command", "rmt-command", "info-script", "new-volume-script") {
		return true
	}
	for i, a := range args {
		letters, dash := strings.CutPrefix(a.text, "-")
		if strings.HasPrefix(letters, "-") || !dash && i > 0 {
			continue
		}
		if end := strings.IndexAny(letters, "CfTXbgKNVHL"); dash && end >= 0 {
			letters = letters[:end] // the rest is its value
		}
		if strings.ContainsAny(letters, "IF") {
			return true
		}
	}
	return false
}

// needsOwnRule reports a command that no rule with * covers: as in Claude
// Code find that runs, deletes or writes and what runs the command in its
// arguments, and git with a program for the other side.
func needsOwnRule(cmd string) bool {
	program, args, ok := commandArguments(cmd)
	if strings.Contains(ruleRunners, " "+program+" ") {
		return true
	}
	switch program {
	case "git":
		for _, sub := range args {
			if !strings.HasPrefix(sub.text, "-") && remoteRuns(sub.text, args) {
				return true
			}
		}
	case "find":
		return !ok || slices.ContainsFunc(args, func(a argument) bool {
			return slices.ContainsFunc([]string{"-exec", "-ok", "-delete", "-rm", "-fprint", "-fls", "-files0-from"}, func(action string) bool {
				return strings.HasPrefix(a.text, action) || a.open && strings.Contains(a.text, action)
			})
		})
	}
	return false
}

// runsInput reports a shell or an interpreter that runs what it is given as
// its input: curl … | sh.
func runsInput(program string, args []shellWord) bool {
	if shellPrograms[program] {
		w, script := shellOperand(args)
		return (w == nil || w.text == "-") && !script && !slices.ContainsFunc(args, func(a shellWord) bool { return a.text == "--version" || a.text == "--help" })
	}
	return runsOthers[program] && program != "find" && !slices.ContainsFunc(args, func(a shellWord) bool { return a.text != "-" })
}
