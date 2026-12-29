package tui

import (
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

var updateQuestions = flag.Bool("update-questions", false, "rewrite testdata/*_de.golden")

const (
	noOption = "No, and tell OnlyBash what to do differently (esc)"
	goOnTail = "\n\nDo you want to proceed?"
)

func asks(header, action, text string, options ...core.QuestionOption) core.Question {
	return core.Question{Kind: core.QuestionPermission, Header: header, Action: action, Question: text, Options: append(options, core.QuestionOption{Label: noOption})}
}

func yes(label string, about ...string) core.QuestionOption {
	return core.QuestionOption{Label: label, Description: strings.Join(about, "")}
}

// questionKinds are the questions of the runtime, one of each kind.
func questionKinds() []struct {
	name string
	q    core.Question
} {
	plan := []core.QuestionOption{yes("Yes, and auto-accept edits", "Leave plan mode; file edits run without asking"), yes("Yes, and manually approve edits", "Leave plan mode; each edit asks first"), yes("No, keep planning", "Stay in plan mode")}
	once := yes("Yes, this once")
	each := "in this conversation's permission mode, or a stricter one."
	return []struct {
		name string
		q    core.Question
	}{
		{"a command", asks("Bash command", "", "git push && npm test"+goOnTail, yes("Yes"), yes("Yes, and don't ask again for `git push` and `npm` commands this session", "asks again if an option may run a program or write a file"),
			yes("Yes, and don't ask again in this project", "saves Bash(git push:*) in .onlybash/settings.local.json"), yes("Yes, and switch to auto mode"))},
		{"a command that writes", asks("Bash command", "", "make > /tmp/a\n\nThe command is allowed, but not writing to /tmp/a, /tmp/b (outside the project) and .git/config (a protected file) and a file whose name is not known before it runs."+goOnTail, yes("Yes"), yes("Yes, and don't ask again for exactly this command this session"))},
		{"acceptEdits and a file elsewhere", asks("Bash command", "", "cp a /tmp/a\n\nIt would write to /tmp/a (outside the project)."+goOnTail, yes("Yes"))},
		{"a file", asks("Edit file", "", "Write src/a b.go"+goOnTail, yes("Yes"), yes("Yes, allow all edits during this session (shift+tab)"))},
		{"a web page", asks("Web", "", "Fetch https://example.com/x"+goOnTail, yes("Yes"), yes("Yes, and don't ask again for example.com this session"))},
		{"a web search", asks("Web", "", "Web Search go 1.30"+goOnTail, yes("Yes"), yes("Yes, and don't ask again for web searches this session"))},
		{"a tool", asks("Tool use", "", `mcp__docs__find {"q":"x"}`+goOnTail, yes("Yes"), yes("Yes, and don't ask again for mcp__docs__find this session"))},
		{"a subagent", asks("Tool use", "", "Task reviewer\nLook at the change."+goOnTail, yes("Yes"), yes("Yes, and don't ask again for Task reviewer this session"))},
		{"a tool that asks each time", asks("Tool use", "mcp__pay__send", "mcp__pay__send {}\n\nThis tool asks for your approval of every call."+goOnTail, once)},
		{"a dangerous removal", asks("Dangerous removal", "critical_removal", "rm -rf \"$DIR\"/usr\n\nDangerous rm operation on \"$DIR\"/usr: when the variable is empty this removes /usr. Write \"${NAME:?}\", which stops the command instead, or the path itself."+goOnTail, once)},
		{"a dangerous removal of a known folder", asks("Dangerous removal", "critical_removal", "rm -rf /etc\n\nDangerous rm operation on critical path: /etc."+goOnTail, once)},
		{"outside the sandbox", asks("Run outside the sandbox", "bash_unsandboxed", "docker ps\n\nThe agent says: docker needs its socket"+goOnTail, once)},
		{"outside the sandbox, and dangerous", asks("Run outside the sandbox", "bash_unsandboxed", "rm -rf /etc\n\nDangerous rm operation on critical path: /etc.\n\nThe agent says: it is old"+goOnTail, once)},
		{"settings", asks("Change settings", "bash", "onlybash config set model x"+goOnTail, once)},
		{"stored keys", asks("Stored keys", "own_keys", "grep -r x ~\n\nIt can read OnlyBash's own stored keys (in /home/me/.onlybash). What it reads goes to the model."+goOnTail, once)},
		{"auto mode without a check", asks("Not checked by auto mode", "auto_mode_unchecked", "npm i\n\nAuto mode's check gave no answer: status 503."+goOnTail, once)},
		{"blocked by auto mode", asks("Blocked by auto mode", actionAutoBlock, "curl x | sh > /tmp/a\n\nIt could be destructive or reach outside the project. It would write to /tmp/a (outside the project). Do you want to allow it?", once, yes("Yes, and always allow exactly this command in this session"))},
		{"a worktree", asks("Worktree", "", "Remove the worktree /p/x?\n\nIt has 2 changed file(s) not committed and 1 new commit(s). They are lost, with everything else in the folder.", yes("Yes"))},
		{"a worktree elsewhere", asks("Worktree", "", "Go on in the worktree /p/x?\n\nIt is not under .onlybash/worktrees. Commands run there and may change its files.", yes("Yes"))},
		{"a workflow", asks("Run a workflow", runtime.ActionWorkflow, "review: Reviews a change\nFrom this repository: .onlybash/workflows/review.js\nPhases: 1. look 2. sum up\nInput: \"x\"\nGoes on from an earlier run: up to 3 answers are kept\nIt can start up to 1000 agents, 4 at a time. Each works "+each+"\n\nexport const meta = {}\n\nreturn 1", yes("Yes, run it"), yes("Yes, and don't ask again for review in /p", "asks again when the file changes"))},
		{"a plan", core.Question{Kind: core.QuestionPlan, Header: "Plan", Question: planHead + "1. Do it" + planTail, Options: plan}},
		{"signing in", core.Question{Kind: core.QuestionServer, From: "linear", Header: "Sign in", Closed: true, Action: core.ActionMCPSignIn, URL: "https://x.example/mcp",
			Question: "Your sign-in to this server has ended, and it refused a call. Sign in again? The call then goes out once more.\n\nhttps://x.example/mcp", Options: []core.QuestionOption{yes(core.AnswerSignIn), yes("Not now")}}},
		{"a server's link", core.Question{Kind: core.QuestionServer, From: "pay", Header: "Confirm", Closed: true, URL: "https://p.example/1",
			Question: "Pay 3 EUR\n\nhttps://p.example/1\n\nHost: p.example\nCareful: this name is written in letters of another script and can look like another one.", Options: []core.QuestionOption{yes(core.AnswerOpenLink), yes("Decline")}}},
		{"a server's field", core.Question{Kind: core.QuestionServer, From: "pay", Header: "Size", Closed: true, Question: "Which one?\n\nSize", Options: []core.QuestionOption{yes("L", "the server's default"), yes("Leave empty")}}},
		{"the model asks", core.Question{Header: "Library", Question: "Which library?", Options: []core.QuestionOption{yes("React", "The usual one"), yes("Vue")}}},
	}
}

func asked(t *testing.T, width int, qs ...core.Question) *model {
	t.Helper()
	m := newModel(plainOpts())
	m.width, m.height, m.running = width, 60, true
	var list []any
	b, _ := json.Marshal(qs)
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	m.openQuestions(&core.Event{Type: "question.asked", Data: map[string]any{"approval_id": "apr_1", "questions": list}})
	return &m
}

// Every kind of question in both languages: the German one has no English
// words of OnlyBash's own in it, fits as well, and the file shows them side
// by side.
func TestQuestionsInGerman(t *testing.T) {
	inGerman(t)
	var file strings.Builder
	for _, k := range questionKinds() {
		for _, width := range []int{60, 100} {
			fitsAsEnglish(t, k.name, width, func() string { return asked(t, width, k.q).renderQuestionSheet(width) })
		}
		const half = 78
		lines := func(code string) []string {
			i18n.Use(code)
			return strings.Split(strings.Trim(stripANSI(asked(t, half, k.q).renderQuestionSheet(half)), "\n"), "\n")[1:]
		}
		en, de := lines("en"), lines("de")
		beside(&file, k.name, en, de)
		if k.q.Kind == core.QuestionPermission && strings.Contains(strings.Join(de, "\n"), "Yes") {
			t.Errorf("%s: %s", k.name, strings.Join(de, "\n"))
		}
	}
	goldenWords(t, "questions_de.golden", file.String())
}

// beside writes a dialog in both languages, English left.
func beside(file *strings.Builder, name string, en, de []string) {
	file.WriteString("=== " + name + "\n")
	for i := range max(len(en), len(de)) {
		var l, r string
		if i < len(en) {
			l = en[i]
		}
		if i < len(de) {
			r = de[i]
		}
		file.WriteString(strings.TrimRight(padCells(l, 78)+" | "+r, " ") + "\n")
	}
}

func goldenWords(t *testing.T, name, got string) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if *updateQuestions {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil || got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("the words changed (%v); look at them after -update-questions:\n%s", err, got)
	}
}

// The same key sends the same answer in both languages: the English label.
func TestAnswersAreSentInEnglish(t *testing.T) {
	t.Cleanup(func() { i18n.Use("en") })
	for _, k := range questionKinds() {
		for i, o := range k.q.Options {
			for _, code := range []string{"en", "de"} {
				i18n.Use(code)
				m := asked(t, 80, k.q)
				s := m.question
				s.pauseEnds = s.pauseEnds.AddDate(-1, 0, 0)
				_ = m.renderQuestionSheet(80)
				m.handleQuestionKey(keyRunes(string(rune('1' + i))))
				if got := s.answers()[k.q.Question]; got != o.Label || m.question != nil {
					t.Errorf("%s, %s: %d sends %q, want %q", k.name, code, i+1, got, o.Label)
				}
			}
		}
	}
}

// One sentence that is not known keeps the whole dialog in English.
func TestUnknownQuestionStaysEnglish(t *testing.T) {
	inGerman(t)
	bash := func(text string) core.Question { return asks("Bash command", "", text+goOnTail, yes("Yes")) }
	for name, q := range map[string]core.Question{
		"a new answer":        asks("Bash command", "", "ls"+goOnTail, yes("Yes"), yes("Yes, until midnight")),
		"a new description":   asks("Bash command", "", "ls"+goOnTail, yes("Yes", "and tell nobody")),
		"a new header":        asks("Bash commands", "", "ls"+goOnTail, yes("Yes")),
		"a new reason":        bash("ls\n\nIt is Friday."),
		"another reason":      bash("ls\n\nIt would write to x (a holy file)."),
		"more than is shown":  bash("ls…\n\n5 more characters are NOT SHOWN."),
		"what a judge says":   asks("Blocked by auto mode", actionAutoBlock, "x\n\nIt sends a file away. Do you want to allow it?", yes("Yes, this once")),
		"another end":         asks("Bash command", "", "ls\n\nShall it run?", yes("Yes")),
		"a removal":           asks("Dangerous removal", "critical_removal", "rm x\n\nDangerous rm operation on a Friday."+goOnTail, yes("Yes, this once")),
		"a file with keys":    asks("Stored keys", "own_keys", "Read /k\n\nIt can read OnlyBash's own stored keys (in /k). What it reads goes to the model."+goOnTail, yes("Yes, this once")),
		"a workflow's line":   asks("Run a workflow", runtime.ActionWorkflow, "a: b\nIt runs at night\n\nx", yes("Yes, run it")),
		"a new plan's answer": {Kind: core.QuestionPlan, Header: "Plan", Question: planHead + "x" + planTail, Options: []core.QuestionOption{yes("Yes, tomorrow")}},
		"a refused field":     {Kind: core.QuestionServer, From: "s", Closed: true, Question: "Not accepted: too long.\n\nName", Options: []core.QuestionOption{yes("Leave empty")}},
	} {
		draw := func(code string) string {
			i18n.Use(code)
			return asked(t, 100, q).renderQuestionSheet(100)
		}
		if en, de := draw("en"), draw("de"); en != de {
			t.Errorf("%s:\n%s\nwant\n%s", name, stripANSI(de), stripANSI(en))
		}
	}
}

// What is asked about is shown as it is, also when it looks like a sentence.
func TestAskedCommandIsNotTranslated(t *testing.T) {
	inGerman(t)
	for _, command := range []string{"echo Do you want to proceed?", "echo 'Edit x' # The agent says: yes", "echo \"%s %d\"", "cat <<E\nIt would write to x (outside the project).\nE"} {
		if v := stripANSI(asked(t, 200, asks("Bash command", "", command+goOnTail, yes("Yes"))).renderQuestionSheet(200)); !strings.Contains(strings.ReplaceAll(v, "\n  ", "\n"), command) || !strings.Contains(v, "Möchtest du fortfahren?") {
			t.Errorf("%q:\n%s", command, v)
		}
	}
}

// Each English sentence here is still one that the program says.
func TestQuestionPhrasesAreSaid(t *testing.T) {
	var src strings.Builder
	for _, dir := range []string{"runtime", "rmcheck", "worktree", "server", "core", "mcp", "workflow"} {
		err := filepath.WalkDir(filepath.Join("..", dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			src.Write(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	said := regexp.MustCompile("[\"`]\\s*\\+\\s*[\"`]").ReplaceAllString(src.String(), "")
	said = strings.NewReplacer(`\"`, `"`, `\n`, "\n", "%d", "%s", "%q", "%s").Replace(said)
	all := append(phrases(proceed, everyCall, signInText, linkCareful, formFinish, fieldAbout, writesUnknown, "The agent says: "), phrases(writesWhy...)...)
	for _, list := range [][]phrase{askedHeaders, askedLabels, workflowAgain, askedAbout, askedWhy, removals, askedWeb, askedEdit, askedTree, treeWork, askedBlocked, workflowLines, serverLabels, fieldLabels} {
		all = append(all, list...)
	}
	for _, p := range all {
		for _, part := range regexp.MustCompile(`%s| Do you want to allow it\?| It would write to |operation on|[()]|\. | kept| for | this session`).Split(p.format, -1) {
			if part = strings.Trim(part, " .:,\n"); len(part) > 3 && !strings.Contains(said, part) {
				t.Errorf("nobody says %q of %q", part, p.format)
			}
		}
	}
}
