package runtime

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// This file finds the commands that a line runs through other programs: sudo,
// env, xargs, find -exec, sh -c and the like. Only what refuses or asks looks
// here (deny and ask rules, a hook's if, the guard of a worktree). An allow
// rule must not: Bash(rm *) is no yes to sudo rm. It sees through the few
// that withoutWrappers takes off.

// runner is a program that runs the command in its arguments.
type runner struct {
	short, long string // its options with a value of their own: letters, names
	operands    int    // what stands before the command: a duration, a file
	script      bool   // a shell reads the arguments, joined
	option      bool   // -c may hold a script
}

// wrappers are those that allow rules know too, as in Claude Code's list.
var wrappers = map[string]runner{
	"timeout": {short: "ks", long: "kill-after signal", operands: 1},
	"time":    {short: "fo", long: "format output"},
	"nice":    {short: "n", long: "adjustment"},
	"nohup":   {}, "command": {}, "builtin": {}, "noglob": {},
	"stdbuf": {short: "ioe", long: "input output error"},
	"xargs":  {short: "adEILnPsJRS", long: "arg-file delimiter max-args max-procs max-chars process-slot-var"},
}

var runnersInside = map[string]runner{
	"sudo": {short: "aCcDghpRrTtUu", long: "auth-type close-from chdir group host prompt chroot role command-timeout type other-user user"},
	"doas": {short: "aCu"},
	"env":  {short: "uCaPLU", long: "unset chdir argv0"},
	"exec": {short: "a"}, "nocorrect": {}, "coproc": {}, "setsid": {}, "chronic": {}, "unbuffer": {}, "busybox": {}, "toybox": {},
	"ionice":     {short: "cnpPu", long: "class classdata pid pgid uid"},
	"flock":      {short: "wE", long: "wait timeout conflict-exit-code", operands: 1, option: true},
	"chrt":       {short: "TPD", long: "sched-runtime sched-period sched-deadline", operands: 1},
	"taskset":    {operands: 1},
	"strace":     {short: "abeEIoOpPsSuUX", long: "attach output env user string-limit interruptible trace trace-path"},
	"caffeinate": {short: "tw"},
	"watch":      {short: "nqs", long: "interval equexit shotsdir", script: true},
	"parallel":   {short: "aCdIjLNnPSs", long: "arg-file colsep delimiter jobs max-args max-lines max-procs sshlogin joblog timeout retries delay results", script: true},
	"eval":       {script: true},
	"su":         {short: "gGsw", long: "group supp-group shell whitelist-environment", option: true},
	"runuser":    {short: "ugGsw", long: "user group supp-group shell whitelist-environment", option: true},
}

var shellPrograms = set("sh bash dash ash zsh ksh mksh fish")

// takesNext reports whether the word after an option is its value.
func (r runner) takesNext(opt string) bool {
	if name, ok := strings.CutPrefix(opt, "--"); ok {
		for _, n := range strings.Fields(r.long) {
			if strings.HasPrefix(n, name) { // it may be shortened
				return true
			}
		}
		return false
	}
	i := strings.IndexAny(opt[1:], r.short)
	return i >= 0 && i == len(opt)-2 // else the rest of the word is the value
}

// command is what of a runner's arguments is the command.
func (r runner) command(args []shellWord) []shellWord {
	for len(args) > 0 && strings.HasPrefix(args[0].text, "-") {
		opt := args[0].text
		args = args[1:]
		if opt == "--" {
			break
		}
		if r.takesNext(opt) && len(args) > 0 {
			args = args[1:]
		}
	}
	return args[min(r.operands, len(args)):]
}

// onlyLooks reports command -v, which looks for a program.
func onlyLooks(name string, args []shellWord) bool {
	return name == "command" && len(args) > 0 && strings.HasPrefix(args[0].text, "-") && strings.ContainsAny(args[0].text, "vV")
}

// commandsInside are the commands of a line and those they run.
func commandsInside(line string) []simpleCommand {
	var out []simpleCommand
	for _, c := range readCommands(line) {
		out = runsInside(out, c, 0)
	}
	return out
}

// runsInside appends c and what it runs. depth counts scripts in scripts.
func runsInside(out []simpleCommand, c simpleCommand, depth int) []simpleCommand {
	for {
		out = append(out, c)
		if len(c.words) < 2 {
			return out
		}
		name, args := programName(c.words[0].text), c.words[1:]
		script := func(text string) {
			if depth < maxNesting && text != "" {
				for _, inner := range readCommands(text) {
					out = runsInside(out, inner, depth+1)
				}
			}
		}
		run, ok := wrappers[name]
		if !ok {
			run, ok = runnersInside[name]
		}
		if short, g := strings.CutPrefix(name, "g"); g && !ok { // GNU's on a Mac
			if run, ok = wrappers[short]; !ok && (short == "env" || short == "find") {
				name, run, ok = short, runnersInside[short], short == "env"
			}
		}
		switch {
		case shellPrograms[name]:
			script(shellScript(args))
			return out
		case name == "trap":
			if args[0].text == "--" {
				args = args[1:]
			}
			script(joinWordTexts(args[:min(1, len(args))])) // the rest are signals
			return out
		case name == "find":
			for i := 0; i < len(args); i++ {
				switch args[i].text {
				case "-exec", "-execdir", "-ok", "-okdir":
					start := i + 1
					for i = start; i < len(args) && args[i].text != ";" && args[i].text != "+"; i++ {
					}
					if start < i && depth < maxNesting {
						end := 0
						if i < len(args) {
							end = args[i].start
						}
						out = runsInside(out, c.from(args[start:i], end), depth+1)
					}
				}
			}
			return out
		case !ok, onlyLooks(name, args):
			return out
		case name == "env":
			if s := splitString(run, args); s != "" {
				script(s)
				return out
			}
		case run.option:
			script(commandOption(args))
		}
		rest := run.command(args)
		if len(rest) == 0 {
			return out
		}
		if run.script {
			script(joinWordTexts(rest))
			return out
		}
		next := c.from(rest, 0)
		next.fed, next.sets = next.fed || name == "xargs", append(slices.Clone(c.sets), assigned(args, rest)...)
		c = next
		if unwrap(&c); len(c.words) == 0 {
			return out
		}
		if len(c.words) < len(next.words) { // a rule may name the wrapper too
			fed, sets := c.fed, c.sets
			out, c = append(out, next), next.from(c.words, 0)
			c.fed, c.sets = fed, sets
		}
	}
}

// from is the command that starts at a later word of c and ends before the
// offset end, or with c when that is 0.
func (c simpleCommand) from(words []shellWord, end int) simpleCommand {
	text, base := c.text, c.words[0].start
	if end > 0 {
		text = text[:min(end-base, len(text))]
	}
	text = strings.TrimSpace(text[min(words[0].start-base, len(text)):])
	return simpleCommand{text: text, words: words, nested: c.nested, prefixed: true, loaded: true, fed: c.fed, sets: c.sets, input: c.input}
}

func joinWordTexts(words []shellWord) string {
	texts := make([]string, len(words))
	for i, w := range words {
		texts[i] = w.text
	}
	return strings.Join(texts, " ")
}

// shellScript is the script in the arguments of a shell, after -c.
func shellScript(args []shellWord) string {
	if w, script := shellOperand(args); script && w != nil {
		return w.text
	}
	return ""
}

// shellOperand is what a shell runs: a script after -c, or a file. It is nil
// when the shell reads its input.
func shellOperand(args []shellWord) (w *shellWord, script bool) {
	for i := 0; i < len(args); i++ {
		opt := args[i].text
		switch {
		case opt == "--":
		case len(opt) > 1 && (opt[0] == '-' || opt[0] == '+'):
			if strings.HasPrefix(opt, "--") {
				if opt == "--rcfile" || opt == "--init-file" {
					i++
				}
				continue
			}
			script = script || opt[0] == '-' && strings.Contains(opt, "c")
			if !script && opt[0] == '-' && strings.Contains(opt, "s") {
				return nil, false
			}
			if last := opt[len(opt)-1]; last == 'o' || last == 'O' {
				i++
			}
		default:
			return &args[i], script
		}
	}
	return nil, script
}

// commandOption is the value of -c, which may stand after an operand.
func commandOption(args []shellWord) string {
	for i, a := range args {
		if v, ok := strings.CutPrefix(a.text, "--command="); ok {
			return v
		}
		if i+1 < len(args) && (a.text == "--command" || strings.HasPrefix(a.text, "-") && !strings.HasPrefix(a.text, "--") && strings.HasSuffix(a.text, "c")) {
			return args[i+1].text
		}
	}
	return ""
}

// splitString is the command that env -S takes out of one word, with the
// words after it.
func splitString(env runner, args []shellWord) string {
	for i := 0; i < len(args) && strings.HasPrefix(args[i].text, "-"); i++ {
		opt, rest := args[i].text, args[i+1:]
		if v, ok := strings.CutPrefix(opt, "--split-string="); ok {
			return v + " " + joinWordTexts(rest)
		}
		if at := strings.IndexByte(opt, 'S'); at > 0 && opt[1] != '-' && !strings.ContainsAny(opt[1:at], env.short) {
			return opt[at+1:] + " " + joinWordTexts(rest)
		}
		if opt == "--split-string" {
			return joinWordTexts(rest)
		}
		if env.takesNext(opt) {
			i++
		}
	}
	return ""
}

// allowedWrapper is what an allow rule looks past, as Claude Code's
// documentation lists it, written so that every shell reads it alike. time
// takes no other option: with -o it writes a file.
var allowedWrapper = lazyregexp.New(`^(?:timeout(?:[ \t]+(?:--foreground|--preserve-status|--verbose|-v|(?:-k|-s|--signal|--kill-after)[ \t]+\w+|-[ks]\w+|--(?:signal|kill-after)=\w+))*[ \t]+[0-9.]+[smhd]?|time(?:[ \t]+-p)?|nice(?:[ \t]+-n[ \t]*-?[0-9]+|[ \t]+-[0-9]+|[ \t]+--adjustment=-?[0-9]+)?|nohup|builtin|noglob|command(?:[ \t]+-p)?|stdbuf(?:[ \t]+-[ioe][ \t]*\w+|[ \t]+--(?:input|output|error)=\w+)+)[ \t]+`)

var (
	leadingAssignment = lazyregexp.New(`^([A-Za-z_][A-Za-z0-9_]*)=([^ \t]*)[ \t]+`)
	xargsProgram      = lazyregexp.New(`^xargs[ \t]+([a-z0-9]+)(?:[ \t]|$)`)
)

// withoutWrappers is the command that an allow rule may be about when known
// harmless variables, wrappers or xargs stand before it, or "". Behind xargs
// there are only programs that read whatever words it adds.
func withoutWrappers(cmd string) string {
	rest := cmd
	for {
		m := leadingAssignment.FindStringSubmatch(rest)
		if m == nil || !safeAssignment(m[1], m[2]) {
			break
		}
		rest = rest[len(m[0]):]
	}
	for {
		w := allowedWrapper.FindStringSubmatch(rest)
		if w == nil {
			break
		}
		rest = rest[len(w[0]):]
	}
	if m := xargsProgram.FindStringSubmatch(rest); m != nil && strings.Contains(harmlessPrograms, " "+m[1]+" ") {
		rest = strings.TrimLeft(strings.TrimPrefix(rest, "xargs"), " \t")
	}
	if rest == cmd || strings.HasPrefix(rest, "-") {
		return ""
	}
	return rest
}
