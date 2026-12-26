package runtime

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

const (
	shipWriteOut = "write commands out: no aliases, no program from a variable or an output, no git settings that change what a push or a hook does"
	shipGhOnly   = "gh only reads, opens, edits (not the base) and comments on the pull request, reruns jobs, answers a review comment (gh api …/pulls/N/comments/ID/replies -f body=…) and resolves a thread (gh api graphql, one resolveReviewThread, written out)"
	shipPushOnly = "a push is git push -u origin BRANCH: never forced, no tags, no deleting, no refspec"
)

// The patterns read a command as its words, each ended by a line break.
// \x01 ends a word that the shell changes, and starts one that it may split.
var (
	// gitVars are variables that give git other settings.
	gitVars = lazyregexp.New(`^GIT_(CONFIG|SSH|EXEC_PATH)\w*=`)
	// varProgram is a program in a variable that looks like git or gh.
	varProgram = lazyregexp.New(`\n(merge\n|push\n|review\n|repo\n|workflow\n|auth\ntoken|api\n(.*\n)*.*(repos/|graphql))`)
	// apiHost is GitHub's API without gh, or gh's file with the token.
	apiHost = lazyregexp.New(`(?i)^(curl|wget|https?|xh|python[0-9.]*|node|ruby|perl|php|deno|bun)\n(?s:.*)(api|uploads)\.github\.com|\n[^\n ]*gh/hosts\.yml\n`)
	// stdinFile is a name for the input of a program.
	stdinFile = lazyregexp.New(`^(-$|/dev/|/proc/)`)
	fedWords  = lazyregexp.New(`^(git|gh)\n$|^git\npush\n|^gh\napi\n`)

	gitOptions  = lazyregexp.New(`^git\n((-[Cc]|--git-dir|--work-tree|--namespace|--config-env|--attr-source)\n.*\n|-.*\n)+`)
	gitSets     = lazyregexp.New(`(?i)^git\n(.*\n)*(-c\n?|--config-env[=\n])([^\n=]*\x01|(alias|remote|push|url|branch|include(if)?|credential|core\.(hooks|ssh|gitp)[a-z]*)[.=])`)
	gitReads    = lazyregexp.New(`^git\nconfig\n(--(global|local|system|worktree|includes|show-origin|show-scope)\n)*(get\n|list\n|-l\n|--get|--list|[^-\n]*\.[^\n]*\n$)`)
	gitNever    = lazyregexp.New(`(?i)^git\n(.*\x01|config\n((-.*\n)*(set\n)?.*\x01|(.*\n)*(-e\n|--ed|edit\n|(alias|remote|push|url|branch|include(if)?|credential)[.\n]|core\.(hooks|ssh|gitp)))|remote\n(-.*\n)*(add|set-url|rename|rm|remove)\n|credential|send-pack|http-push|update-ref|subtree\n(.*\n)*push\n|submodule\n(.*\n)*foreach\n|rebase\n(.*\n)*(-x|--ex)|bisect\nrun\n|tag\n([^-]|-[asfmud]|--(a|si|m|fi|fo|d|loc)))`)
	gitPush     = lazyregexp.New(`^git\npush\n((-[unvq]+|--(set-up|verb|dry|prog|porc|atom|no-ver)[a-z-]*)\n)*\w[\w.-]*\n((-[unvq]+|--(set-up|verb|dry|prog|porc|atom|no-ver)[a-z-]*)\n|[^-+:*\n\x01][^:*\n\x01]*\n)+$`)
	headsPrefix = lazyregexp.New(`^(refs/)?heads/`)
	notHead     = lazyregexp.New(`\n(HEAD|@|tag|(refs/)?tags/.*)\n`)

	pushes    = lazyregexp.New(`^git\n(push|commit)\n|^gh\n(.*\n)*(create|new)\n`)
	usesBase  = lazyregexp.New(`^git\n(push|checkout|switch)\n`)
	leaveWork = lazyregexp.New(`^git\n(stash|reset|checkout|add\n(.*\n)*(--all|--update|-[a-zA-Z]*[Au]|\.|:/|\*\x01?)|commit\n(.*\n)*(--all|-[^-mFCctuS\n]*a.*))\n`)

	// What gh may do. Between the words only -R may stand: gh takes the word
	// after another option for its value.
	ghMay  = lazyregexp.New(`^gh\n(-R\n?[^\n\x01]+\n|--repo[\n=][^\n\x01]+\n)*(--version|--help|help|version|auth\nstatus|repo\nview|(pr\n(-R\n?[^\n\x01]+\n|--repo[\n=][^\n\x01]+\n)*(view|checks|diff|list|status|create|comment|edit|ready)|run\n(view|list|watch|rerun)|issue\n(view|list|status)))\n`)
	ghNot  = lazyregexp.New(`^gh\n((.*\n)*edit\n(.*\n)*(--base|-[a-zA-Z]*B)|auth\n(.*\n)*(--show|-[a-z]*t))`)
	apiGet = lazyregexp.New(`(?i)^gh\napi\n([^-\n]+\n)?(-X\n?|--method[\n=])get\n`)
	// apiSends finds a method, apiFields fields, which make it a POST.
	apiSends  = lazyregexp.New(`\n(-[a-zA-Z]*X|--method)`)
	apiFields = lazyregexp.New(`\n(-[a-zA-Z]*[fF]|--(raw-)?field|--input)`)
	// apiPost may name two paths, which gh refuses by itself.
	apiPost   = lazyregexp.New(`^gh\napi\n((-X\n?|--method[\n=])POST\n|(-[fF]\n?|--(raw-)?field[\n=])[\w\[\]]+=.*\n|(-q\n?|--jq[\n=]).+\n|(-H\n?|--header[\n=])(Accept|X-GitHub-Api-Version):.*\n|(-i|--include|--silent|--paginate|--slurp)\n|graphql\n|/?repos/[^/\n?#]+/[^/\n?#]+/pulls/[^/\n?#]+/comments(/[^/\n?#]+/replies)?\x01?\n)+$`)
	apiReply  = lazyregexp.New(`/replies\x01?\n|(\n|-[fF]|field=)in_reply_to=`)
	graphText = lazyregexp.New(`(?:\n|-[fF]|field=)query=(.*)\n`)
	// graphMay is a mutation with one call, which resolves or answers a thread.
	graphMay = lazyregexp.New(`^\s*mutation[^{]*\{\s*(resolveReviewThread|addPullRequestReviewThreadReply)\s*\(("(\\.|[^"\\])*"|[^()"])*\)\s*\{[\s\w{}]*$`)
)

// refuse holds in every permission mode: no command of a turn of /ship or of
// a watch may merge, approve or force-push. It reads the commands of the line
// and those they run; what a program does by itself it cannot tell.
func (t *shipTurn) refuse(class permClass, line string) *toolResult {
	if t == nil || class != permExec {
		return nil
	}
	if why := t.wrongLine(line); why != "" {
		r := errorResult("Nothing was run: in a turn of /ship or /steward, %s. If that names a form that does what you need, use it; do not get round this in any other way, but tell the person.", why)
		r.refused = true
		return &r
	}
	return nil
}

func (t *shipTurn) wrongLine(line string) string {
	for _, c := range commandsInside(line) {
		if why := t.wrong(&c); why != "" {
			return why
		}
	}
	return ""
}

func (t *shipTurn) wrong(c *simpleCommand) string {
	text, sets := "", c.sets
	for i, w := range c.words {
		part := strings.ReplaceAll(w.text, "\n", " ")
		if i == 0 {
			part = programName(part)
		}
		if w.open || w.subst {
			part += "\x01"
			if !w.quoted && (w.text == "" || w.text[0] == '$') {
				part = "\x01" + part
			}
		}
		text += part + "\n"
	}
	if before, _, _ := strings.Cut(text, "\n"); before != "" && strings.Contains("export declare typeset local readonly", before) {
		sets = append(sets[:len(sets):len(sets)], c.words[1:]...)
	}
	for _, w := range sets {
		_, value, _ := strings.Cut(w.text, "=")
		if gitVars.MatchString(w.text) && value != "/dev/null" || strings.Contains(value, " ") && t.wrongLine(value) != "" {
			return shipWriteOut
		}
	}
	if len(c.words) == 0 {
		return ""
	}

	name, args := programName(c.words[0].text), c.words[1:]
	switch first := c.words[0]; {
	case first.open || first.subst:
		if len(args) == 0 && text[0] == 1 && !strings.Contains(text, "/") || varProgram.MatchString(text) {
			return shipWriteOut
		}
		return ""
	case (name == "eval" || name == "trap") && slices.ContainsFunc(args, func(w shellWord) bool { return w.subst && strings.TrimSpace(w.text) == "" }):
		return shipWriteOut
	case shellPrograms[name] || name == "source" || name == ".":
		return t.wrongShell(c, name, args)
	case apiHost.MatchString(text), c.input != nil && apiHost.MatchString(text+*c.input):
		return "only gh talks to GitHub's API, and its token stays where it is"
	case name == "glab" || name == "hub":
		return shipGhOnly
	case name != "git" && name != "gh":
		return ""
	}

	if gitSets.MatchString(text) {
		return shipWriteOut
	}
	text = gitOptions.ReplaceAllString(text, "git\n")
	push := strings.HasPrefix(text, "git\npush\n")
	switch {
	case c.fed && fedWords.MatchString(text):
		return shipWriteOut
	case len(args) == 0:
		return ""
	case name == "gh" && !ghAllowed(text):
		return shipGhOnly
	case gitNever.MatchString(text) && !gitReads.MatchString(text):
		return shipWriteOut
	case push && (!gitPush.MatchString(text) || notHead.MatchString(text)):
		return shipPushOnly
	case t.noPush != "" && pushes.MatchString(text):
		return "nothing is committed or pushed, because " + t.noPush
	case t.alone && leaveWork.MatchString(text):
		return "the person is away and their own work may be here: name the files for git add and git commit, and no git stash, reset or checkout"
	case usesBase.MatchString(text):
		for _, w := range args {
			b := headsPrefix.ReplaceAllString(w.text, "")
			if b != "" && slices.Contains(t.bases, b) {
				return b + " is left alone, which the pull request is to be merged into"
			}
			if push && t.tagged(b) {
				return shipPushOnly
			}
		}
	}
	return ""
}

// wrongShell reads the program that a shell gets as its input, when the line
// has it.
func (t *shipTurn) wrongShell(c *simpleCommand, name string, args []shellWord) string {
	var w *shellWord
	script := false
	if shellPrograms[name] {
		w, script = shellOperand(args)
	} else if len(args) > 0 {
		w = &args[0]
	}
	switch {
	case w != nil && script && (!w.subst || strings.TrimSpace(w.text) != ""):
		return "" // commandsInside has read it
	case w != nil && !script && !w.subst && !stdinFile.MatchString(w.text):
		return "" // a file
	case len(args) == 1 && args[0].text == "--version":
		return ""
	case script || c.input == nil || w != nil && w.subst:
		return "a shell gets its program with -c or as a file, not through a pipe"
	}
	return t.wrongLine(*c.input)
}

// ghAllowed is the list of what gh may do.
func ghAllowed(text string) bool {
	if !strings.HasPrefix(text, "gh\napi\n") {
		return ghMay.MatchString(text) && !ghNot.MatchString(text)
	}
	if strings.Contains(text, "\n\x01") {
		return false // it could hold options
	}
	rest := apiGet.ReplaceAllString(text, "\n")
	if !apiSends.MatchString(rest) && (rest != text || !apiFields.MatchString(rest)) {
		return true
	}
	if !apiPost.MatchString(text) {
		return false
	}
	query := graphText.FindAllStringSubmatch(text, -1)
	if !strings.Contains(text, "\ngraphql\n") {
		return apiReply.MatchString(text)
	}
	if len(query) != 1 {
		return false
	}
	q := query[0][1]
	return !strings.HasPrefix(q, "@") && !strings.Contains(q, "\x01") && (!strings.Contains(q, "mutation") || graphMay.MatchString(q))
}
