package tui

// A question in the language of the interface.
//
// The runtime asks in English, and an answer is sent back as the English
// label it came with, by its place in the list. Here is only what the person
// reads. A permission prompt has to say exactly what the English one says, so
// it is all or nothing: every sentence in it must be one of those below, and
// if one is not, or has no translation, the whole dialog stays in English,
// its keys included. The command, the file and what the agent says are never
// touched.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

// tongue is the language of one dialog: that of the interface, or English.
type tongue bool

// say is a marked literal in it.
func (t tongue) say(text string) string {
	if !t {
		return text
	}
	return i18n.Look(text)
}

func (t tongue) sayf(format string, args ...any) string {
	return fmt.Sprintf(t.say(format), args...)
}

// saidQuestion is a question as it is shown.
type saidQuestion struct {
	tongue
	header, text  string
	labels, about []string // of the options
}

// saidQuestion says the question on the open tab.
func (m *model) saidQuestion(s *questionSheet) saidQuestion {
	if s.tab >= len(s.questions) {
		return saidQuestion{tongue: s.tongue()}
	}
	q := &s.questions[s.tab]
	text := m.planAsked(s, q.Question, s.tongue())
	if i18n.Current() != "en" {
		if out, ok := sayQuestion(q, text); ok {
			return out
		}
	}
	out := saidQuestion{header: q.Header, text: text}
	for _, o := range q.Options {
		out.labels, out.about = append(out.labels, o.Label), append(out.about, o.Description)
	}
	return out
}

// tongue is the language of what the dialog says besides the open question.
func (s *questionSheet) tongue() tongue {
	if s == nil || i18n.Current() == "en" {
		return false
	}
	_, ok := sayQuestion(&s.questions[0], s.questions[0].Question)
	return tongue(ok)
}

// phrase is an English sentence with a %s for each thing in it. args turns
// those that are words too; without it they stay as they are.
type phrase struct {
	format string
	args   func([]string) bool
}

func phrases(formats ...string) []phrase {
	out := make([]phrase, len(formats))
	for i, f := range formats {
		out[i].format = f
	}
	return out
}

// sayAs translates text if it is one of ps: all of it.
func sayAs(text string, ps []phrase) (string, bool) {
	for _, p := range ps {
		if args, ok := matchPhrase(text, p.format); ok && i18n.Has(p.format) && (p.args == nil || p.args(args)) {
			of := make([]any, len(args))
			for i, a := range args {
				of[i] = a
			}
			return fmt.Sprintf(i18n.Look(p.format), of...), true
		}
	}
	return "", false
}

// matchPhrase takes text apart: what stands where format has a %s.
func matchPhrase(text, format string) ([]string, bool) {
	parts := strings.Split(format, "%s")
	for i := range parts {
		parts[i] = strings.ReplaceAll(parts[i], "%%", "%")
	}
	last := len(parts) - 1
	if last == 0 {
		return nil, text == parts[0]
	}
	rest, ok := strings.CutPrefix(text, parts[0])
	if !ok {
		return nil, false
	}
	if rest, ok = strings.CutSuffix(rest, parts[last]); !ok {
		return nil, false
	}
	args := make([]string, 0, last)
	for _, sep := range parts[1:last] {
		a, more, found := strings.Cut(rest, sep)
		if !found {
			return nil, false
		}
		args, rest = append(args, a), more
	}
	args = append(args, rest)
	return args, !slices.Contains(args, "")
}

// firstArg is a phrase's args for a first argument that say translates.
func firstArg(say func(string) (string, bool)) func([]string) bool {
	return func(args []string) (ok bool) {
		args[0], ok = say(args[0])
		return ok
	}
}

func lastArg(say func(string) (string, bool)) func([]string) bool {
	return func(args []string) (ok bool) {
		n := len(args) - 1
		args[n], ok = say(args[n])
		return ok
	}
}

var (
	proceed = i18n.Mark("Do you want to proceed?")

	askedHeaders = phrases(i18n.Mark("Edit file"), i18n.Mark("Bash command"), i18n.Mark("Web"), i18n.Mark("Tool use"),
		i18n.Mark("Run a workflow"), i18n.Mark("Worktree"), i18n.Mark("Dangerous removal"), i18n.Mark("Change settings"),
		i18n.Mark("Run outside the sandbox"), i18n.Mark("Not checked by auto mode"), i18n.Mark("Stored keys"),
		i18n.Mark("Blocked by auto mode"))

	askedLabels = append(phrases(
		i18n.Mark("Yes"), i18n.Mark("Yes, this once"), i18n.Mark("Yes, run it"),
		i18n.Mark("Yes, allow all edits during this session (shift+tab)"),
		i18n.Mark("Yes, and don't ask again for exactly this command this session"),
		i18n.Mark("Yes, and always allow exactly this command in this session"),
		i18n.Mark("Yes, and don't ask again in this project"),
		i18n.Mark("Yes, and switch to auto mode"),
		i18n.Mark("Yes, and don't ask again for web searches this session"),
		i18n.Mark("No, and tell OnlyBash what to do differently (esc)")),
		phrase{i18n.Mark("Yes, and don't ask again for %s commands this session"), firstArg(sayCommands)},
		phrase{i18n.Mark("Yes, and don't ask again for %s this session"), firstArg(sayTool)})
	workflowAgain = phrases(i18n.Mark("Yes, and don't ask again for %s in %s"))

	askedAbout = phrases(i18n.Mark("asks again if an option may run a program or write a file"), i18n.Mark("asks again when the file changes"),
		i18n.Mark("saves %s in %s"))

	// Why a command is asked about.
	askedWhy = append(removalWhy,
		phrase{i18n.Mark("It would write to %s."), firstArg(sayWrites)},
		phrase{i18n.Mark("The command is allowed, but not writing to %s."), firstArg(sayWrites)})

	removalWhy = append(phrases(
		i18n.Mark("It can read OnlyBash's own stored keys."),
		i18n.Mark("Dangerous rm operation not ruled out: the shell may read this command differently than it was parsed.")),
		phrase{i18n.Mark("Dangerous %s operation on %s."), lastArg(sayRemoval)})

	removals = phrases(
		i18n.Mark("critical path: %s (Git Bash reads a lone backslash as the root of the drive)"),
		i18n.Mark("critical path: %s (when the command at its end prints nothing)"),
		i18n.Mark("mounted drive path: %s (when the command at its end prints nothing)"),
		i18n.Mark("critical path: %s"),
		i18n.Mark("mounted drive path: %s"),
		i18n.Mark("%s: the path does not say which drive it is on"),
		i18n.Mark("%s: what the command inside prints is not known before it runs. Run that command first, then remove the paths it prints by name"),
		i18n.Mark("%s: the folder it runs in is not known"),
		i18n.Mark("%s: which folders it reaches is not known before it runs. Name them"),
		i18n.Mark("%s: when the variable is empty this removes %s. Write \"${NAME:?}\", which stops the command instead, or the path itself"))

	writesWhy = []string{i18n.Mark("outside the project"), i18n.Mark("a protected file"), i18n.Mark("this mode asks before files change"),
		i18n.Mark("in a folder that is not known before it runs")}
	writesUnknown = i18n.Mark("a file whose name is not known before it runs")

	askedWeb  = phrases(i18n.Mark("Fetch %s"), i18n.Mark("Web Search %s"))
	askedTool = phrases(i18n.Mark("Task %s"), i18n.Mark("Start a session %s"))
	askedEdit = phrases(i18n.Mark("Edit %s"), i18n.Mark("Write %s"))
	askedTree = []phrase{
		{format: i18n.Mark("Go on in the worktree %s?\n\nIt is not under %s. Commands run there and may change its files.")},
		{i18n.Mark("Remove the worktree %s?\n\nIt has %s. They are lost, with everything else in the folder."), lastArg(sayWork)},
	}
	treeWork = phrases(i18n.Mark("maybe work of its own (a WorktreeCreate hook made it)"), i18n.Mark("changes that cannot be counted"),
		i18n.Mark("%s changed file(s) not committed"), i18n.Mark("commits that cannot be counted"), i18n.Mark("%s new commit(s)"), i18n.Mark("worktrees inside it"))

	askedBlocked = []phrase{
		{format: i18n.Mark("It could be destructive or reach outside the project. Do you want to allow it?")},
		{i18n.Mark("It could be destructive or reach outside the project. It would write to %s. Do you want to allow it?"), firstArg(sayWrites)},
	}

	workflowLines = phrases(i18n.Mark("From this repository: %s"), i18n.Mark("Comes with OnlyBash"), i18n.Mark("From the plugin %s: %s"),
		i18n.Mark("From %s"), i18n.Mark("Written by the model for this task"), i18n.Mark("Phases: %s"), i18n.Mark("Input: %s"),
		i18n.Mark("Goes on from an earlier run: up to %s answer is kept"), i18n.Mark("Goes on from an earlier run: up to %s answers are kept"),
		i18n.Mark("It can start up to %s agents, %s at a time. Each works in this conversation's permission mode, or a stricter one."),
		i18n.Mark("%s agents at a time. Each works in this conversation's permission mode, or a stricter one."),
		i18n.Mark("Size %s: up to %s agents, usually about %s model requests. Its agents end after %s turns in all at the latest; a turn is a request, and each long page that they open costs one more. Auto mode's checks come on top."))

	planLabels = phrases(i18n.Mark("Yes, and auto-accept edits"), i18n.Mark("Yes, and manually approve edits"), i18n.Mark("Yes, and use auto mode"),
		i18n.Mark("Yes, and go back to bypassing permissions"), i18n.Mark("No, keep planning"), i18n.Mark("Yes, with %s"),
		i18n.Mark("Yes, clear context and auto-accept edits"), i18n.Mark("Yes, clear context and use auto mode"),
		i18n.Mark("Yes, clear context and go back to bypassing permissions"), i18n.Mark("Yes, clear context (%s%% used) and auto-accept edits"),
		i18n.Mark("Yes, clear context (%s%% used) and use auto mode"), i18n.Mark("Yes, clear context (%s%% used) and go back to bypassing permissions"))
	planAbout = phrases(i18n.Mark("Leave plan mode; auto mode goes on as before"), i18n.Mark("Leave plan mode; nothing asks, as before"),
		i18n.Mark("Leave plan mode; file edits run without asking"), i18n.Mark("Leave plan mode; each edit asks first"), i18n.Mark("Stay in plan mode"),
		i18n.Mark("Start a new conversation with nothing but the plan"), i18n.Mark("File edits run without asking"), i18n.Mark("Each edit asks first"),
		i18n.Mark("The permission mode stays as it is"), i18n.Mark("Nothing is sent"), i18n.Mark("Send what you changed and commented on, and get a new plan"))

	serverLabels = phrases(i18n.Mark("Open the link"), i18n.Mark("I am done"), i18n.Mark("Accept"), i18n.Mark("Decline"),
		i18n.Mark("Sign in (opens your browser)"), i18n.Mark("Not now"))
	fieldLabels = phrases(i18n.Mark("Leave empty"), i18n.Mark("None of them"))
	fieldAbout  = i18n.Mark("the server's default")
	signInText  = i18n.Mark("Your sign-in to this server has ended, and it refused a call. Sign in again? The call then goes out once more.")
	linkCareful = i18n.Mark("Careful: this name is written in letters of another script and can look like another one.")
	formFinish  = i18n.Mark("Finish in your browser. The call goes on by itself when the server says that you are done.")
)

const notShown = " more characters are NOT SHOWN." // of a very long detail

// sayQuestion translates q, whose text is shown as text. ok is false when a
// part of it is not known: then it is shown as it came.
func sayQuestion(q *core.Question, text string) (out saidQuestion, ok bool) {
	out = saidQuestion{tongue: true, header: q.Header, text: text}
	switch q.Kind {
	case core.QuestionPermission:
		ok = out.permission(q)
	case core.QuestionPlan:
		ok = out.plan(q)
	case core.QuestionServer:
		ok = out.server(q)
	default: // the model's own words
		ok = true
		for _, o := range q.Options {
			out.labels, out.about = append(out.labels, o.Label), append(out.about, o.Description)
		}
	}
	return out, ok
}

// options translates the answers: all of them.
func (out *saidQuestion) options(q *core.Question, labels, about []phrase) bool {
	for _, o := range q.Options {
		label, ok := sayAs(o.Label, labels)
		if !ok {
			return false
		}
		does := ""
		if o.Description != "" {
			if does, ok = sayAs(o.Description, about); !ok {
				return false
			}
		}
		out.labels, out.about = append(out.labels, label), append(out.about, does)
	}
	return true
}

func (out *saidQuestion) permission(q *core.Question) (ok bool) {
	labels := askedLabels
	if q.Action == runtime.ActionWorkflow {
		labels = append(slices.Clip(workflowAgain), askedLabels...)
	}
	if out.header, ok = sayAs(q.Header, askedHeaders); !ok || !out.options(q, labels, askedAbout) || strings.Contains(q.Question, notShown) {
		return false
	}
	switch {
	case q.Action == runtime.ActionWorkflow:
		out.text, ok = sayWorkflow(q.Question)
		return ok
	case q.Header == "Worktree":
		out.text, ok = sayAs(q.Question, askedTree)
		return ok
	case q.Action == actionAutoBlock:
		what, asks, found := cutLast(q.Question, "\n\n")
		if asks, ok = sayAs(asks, askedBlocked); !found || !ok {
			return false
		}
		out.text = what + "\n\n" + asks
		return true
	}
	what, found := strings.CutSuffix(q.Question, "\n\n"+proceed)
	if !found || !i18n.Has(proceed) {
		return false
	}
	switch q.Header {
	case "Edit file":
		what, ok = sayAs(what, askedEdit)
	case "Web":
		what, ok = sayAs(what, askedWeb)
	case "Bash command":
		what, ok = sayUnder(what, askedWhy, false)
	case "Dangerous removal":
		what, ok = sayUnder(what, removalWhy, true)
	case "Stored keys":
		if strings.HasPrefix(what, "Read ") {
			return false // a file, or a command of this name
		}
		what, ok = sayUnder(what, phrases(i18n.Mark("It can read OnlyBash's own stored keys (in %s). What it reads goes to the model.")), true)
	case "Tool use":
		if rest, last, _ := cutLast(what, "\n\n"); last == everyCall {
			what = rest + "\n\n" + i18n.Look(everyCall)
		}
		what, ok = sayTool(what)
	case "Not checked by auto mode":
		what, ok = sayUnder(what, phrases(i18n.Mark("Auto mode's check gave no answer: %s.")), true)
	case "Run outside the sandbox":
		command, says, is := strings.Cut(what, "\n\nThe agent says: ")
		if !is {
			return false
		}
		if command, ok = sayUnder(command, removalWhy, false); ok {
			what = command + "\n\n" + i18n.F("The agent says: %s", says)
		}
	case "Change settings": // the change alone
	default:
		return false
	}
	out.text = what + "\n\n" + i18n.Look(proceed)
	return ok
}

var everyCall = i18n.Mark("This tool asks for your approval of every call.")

// sayUnder translates the reason under a command. A command of several
// paragraphs may end in one that is not known here: then nothing is said.
func sayUnder(what string, why []phrase, must bool) (string, bool) {
	command, reason, found := cutLast(what, "\n\n")
	if !found {
		return what, !must
	}
	said, ok := sayAs(reason, why)
	return command + "\n\n" + said, ok
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// sayCommands is "`git` and `npm`" with the word between them.
func sayCommands(list string) (string, bool) {
	return strings.ReplaceAll(list, "` and `", i18n.T("` and `")), true
}

// sayTool is a tool and what it gets. Most are called by their names.
func sayTool(call string) (string, bool) {
	if said, ok := sayAs(call, askedTool); ok {
		return said, true
	}
	return call, true
}

// sayWrites is a list like "a, b (outside the project) and c (a protected
// file)".
func sayWrites(list string) (string, bool) {
	var out []string
	for {
		if list == writesUnknown {
			return strings.Join(append(out, i18n.Look(list)), i18n.T(" and ")), i18n.Has(list)
		}
		at, why := -1, ""
		for _, w := range writesWhy {
			if i := strings.Index(list, " ("+w+")"); i > 0 && (at < 0 || i < at) {
				at, why = i, w
			}
		}
		if at < 0 || !i18n.Has(why) {
			return "", false
		}
		out = append(out, list[:at]+" ("+i18n.Look(why)+")")
		rest := list[at+len(why)+3:]
		if rest == "" {
			return strings.Join(out, i18n.T(" and ")), true
		}
		var more bool
		if list, more = strings.CutPrefix(rest, " and "); !more {
			return "", false
		}
	}
}

func sayRemoval(where string) (string, bool) { return sayAs(where, removals) }

func sayWork(list string) (string, bool) {
	var out []string
	for _, w := range strings.Split(list, " and ") {
		said, ok := sayAs(w, treeWork)
		if !ok {
			return "", false
		}
		out = append(out, said)
	}
	return strings.Join(out, i18n.T(" and ")), true
}

// sayWorkflow translates what stands above a workflow's script. Its first
// line is its name and what it is for, in its author's words.
func sayWorkflow(text string) (string, bool) {
	head, script, found := strings.Cut(text, "\n\n")
	lines := strings.Split(head, "\n")
	for i, l := range lines[1:] {
		said, ok := sayAs(l, workflowLines)
		if !ok {
			return "", false
		}
		lines[i+1] = said
	}
	return strings.Join(lines, "\n") + "\n\n" + script, found
}

func (out *saidQuestion) plan(q *core.Question) bool {
	out.header = i18n.T("Plan")
	if rest, ok := strings.CutPrefix(out.text, planHead); ok {
		out.text = i18n.T("Here is OnlyBash's plan:") + "\n\n" + rest
	}
	if rest, ok := strings.CutSuffix(out.text, planTail); ok {
		out.text = rest + "\n\n" + i18n.T("Would you like to proceed?")
	}
	return out.options(q, planLabels, planAbout)
}

// server translates what OnlyBash adds to a server's question. The server's
// own words stay as they are.
func (out *saidQuestion) server(q *core.Question) bool {
	if strings.HasPrefix(q.Question, "Not accepted: ") {
		return false // why is in English
	}
	if asksSignIn(q) {
		out.text = strings.Replace(q.Question, signInText, i18n.Look(signInText), 1)
		return strings.HasPrefix(q.Question, signInText) && out.options(q, serverLabels, nil)
	}
	if link := "\n\n" + q.URL + "\n\nHost: "; q.URL != "" {
		message, rest, found := cutLast(out.text, link)
		if !found {
			return false
		}
		rest = strings.Replace(rest, "\n"+linkCareful, "\n"+i18n.Look(linkCareful), 1)
		out.text = message + "\n\n" + q.URL + "\n\n" + i18n.F("Host: %s", rest)
	}
	if rest, ok := strings.CutSuffix(out.text, "\n\n"+formFinish); ok {
		out.text = rest + "\n\n" + i18n.Look(formFinish)
	}
	if n := len(q.Options); n == 2 && q.Closed && q.Options[1].Label == "Decline" && out.options(q, serverLabels, nil) {
		return true
	}
	out.labels, out.about = nil, nil
	for _, o := range q.Options { // the server's, but for ours
		label, about := o.Label, o.Description
		if said, ok := sayAs(label, fieldLabels); ok {
			label = said
		}
		if about == fieldAbout {
			about = i18n.Look(about)
		}
		out.labels, out.about = append(out.labels, label), append(out.about, about)
	}
	return true
}

// saidAnswer is an answer for the transcript: one of OnlyBash's own labels is
// shown as it was in the dialog.
func saidAnswer(q *core.Question, answer string) string {
	labels := planLabels
	switch q.Kind {
	case core.QuestionPlan:
	case core.QuestionServer:
		labels = append(slices.Clip(serverLabels), fieldLabels...)
	default:
		return answer
	}
	if said, ok := sayAs(answer, labels); ok {
		return said
	}
	return answer
}
