package runtime

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// mergingCall finds in a call of the API what merges, approves or moves a
// branch.
var mergingCall = lazyregexp.New(`(?i)/merges?\b|/git/refs|/approve\b|mergepullrequest|automerge|enqueuepullrequest|mergebranch|updaterefs?\b|event["']?\s*[:=]\s*["']?approve`)

// refuse holds in every permission mode: no command of a turn of /ship or of
// a watch may merge, approve or force-push. It reads the commands of the line
// and those they run; what a program does by itself it cannot tell.
func (t *shipTurn) refuse(class permClass, line string) *toolResult {
	if t == nil || class != permExec {
		return nil
	}
	for _, c := range commandsInside(line) {
		if why := t.wrong(c.words); why != "" {
			r := errorResult("Nothing was run: %s. Do not look for another way; when it is needed, tell the person, who does it.", why)
			r.refused = true
			return &r
		}
	}
	return nil
}

func (t *shipTurn) wrong(words []shellWord) string {
	if len(words) < 2 {
		return ""
	}
	name, args := strings.TrimSuffix(programName(words[0].text), ".exe"), words[1:]
	unknown := words[0].open || words[0].subst
	if name == "gh" || name == "glab" || unknown {
		if why := t.wrongHub(args); why != "" {
			return why
		}
	}
	if name == "git" || unknown {
		return t.wrongGit(args)
	}
	return ""
}

const (
	neverMerges = "/ship and /steward never merge, approve or turn on auto-merge; that is for the person"
	writeItOut  = "in a turn of /ship or /steward, write commands of git and gh out, without variables or $(…) in the subcommand or the branch"
)

func (t *shipTurn) wrongHub(args []shellWord) string {
	var sub []shellWord
	var all strings.Builder
	approves, input := false, false
	for i, w := range args {
		all.WriteString(w.text + "\n")
		switch {
		case i > 0 && (args[i-1].text == "-R" || args[i-1].text == "--repo"):
		case !strings.HasPrefix(w.text, "-"):
			sub = append(sub, w)
			input = input || strings.Contains(w.text, "=@")
		default:
			approves = approves || strings.HasPrefix(w.text, "--approve") || strings.HasPrefix(w.text, "-a")
			input = input || strings.HasPrefix(w.text, "--input") || strings.Contains(w.text, "=@")
		}
	}
	if len(sub) == 0 {
		return ""
	}
	what, verb := sub[0], shellWord{}
	if len(sub) > 1 {
		verb = sub[1]
	}
	unclear := func(w shellWord) bool { return w.open || w.subst }
	switch {
	case unclear(what) || (what.text == "pr" || what.text == "mr") && unclear(verb):
		return writeItOut
	case what.text == "alias":
		return writeItOut
	case what.text == "pr" || what.text == "mr":
		if verb.text == "merge" || verb.text == "accept" || verb.text == "approve" || verb.text == "review" && approves {
			return neverMerges
		}
		if t.noPush != "" && (verb.text == "create" || verb.text == "new") {
			return "no pull request is opened, because " + t.noPush
		}
	case what.text == "api":
		text := all.String()
		if mergingCall.MatchString(text) {
			return neverMerges
		}
		if input && (strings.Contains(text, "graphql") || strings.Contains(text, "/reviews")) {
			return "in a turn of /ship or /steward, give this call its fields on the command line and not from a file"
		}
	}
	return ""
}

func (t *shipTurn) wrongGit(args []shellWord) string {
	for len(args) > 0 && strings.HasPrefix(args[0].text, "-") {
		if strings.Contains(strings.ToLower(args[0].text), "alias.") {
			return writeItOut
		}
		skip := 1
		if slices.Contains([]string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env"}, args[0].text) && len(args) > 1 {
			if strings.HasPrefix(strings.ToLower(args[1].text), "alias.") {
				return writeItOut
			}
			skip = 2
		}
		args = args[skip:]
	}
	if len(args) == 0 {
		return ""
	}
	sub, args := args[0], args[1:]
	if sub.open || sub.subst {
		return writeItOut
	}
	short := func(letter string) bool {
		return slices.ContainsFunc(args, func(w shellWord) bool {
			return len(w.text) > 1 && w.text[0] == '-' && w.text[1] != '-' && strings.Contains(w.text, letter)
		})
	}
	has := func(names ...string) bool {
		return slices.ContainsFunc(args, func(w shellWord) bool { return slices.Contains(names, w.text) })
	}
	const alone = "the person did not send this turn, and their own work may be in this folder: git "
	switch sub.text {
	case "push", "send-pack":
		if t.noPush != "" {
			return "nothing is pushed, because " + t.noPush
		}
		return t.wrongPush(args)
	case "commit":
		if t.noPush != "" {
			return "nothing is committed, because " + t.noPush
		}
		if t.alone && (has("--all") || slices.ContainsFunc(args, commitsAll)) {
			return alone + "commit -a is refused. Name the files"
		}
	case "config":
		if slices.ContainsFunc(args, func(w shellWord) bool { return strings.HasPrefix(strings.ToLower(w.text), "alias.") }) {
			return writeItOut
		}
	case "stash", "reset":
		if t.alone {
			return alone + sub.text + " is refused"
		}
	case "add":
		if t.alone && (has("--all", "--update", ".", ":/", "*") || short("A") || short("u")) {
			return alone + "add takes files by name only"
		}
	case "checkout", "switch":
		if t.alone && sub.text == "checkout" {
			return alone + "checkout is refused"
		}
		if slices.ContainsFunc(args, func(w shellWord) bool { return slices.Contains(t.bases, w.text) }) && !short("b") && !short("c") {
			return "the branch of the pull request stays checked out"
		}
	}
	return ""
}

// commitsAll finds -a in the letters of an option of git commit, before one
// that takes the rest of the word.
func commitsAll(w shellWord) bool {
	letters, ok := strings.CutPrefix(w.text, "-")
	if !ok || strings.HasPrefix(letters, "-") {
		return false
	}
	if i := strings.IndexAny(letters, "mFCctuS"); i >= 0 {
		letters = letters[:i]
	}
	return strings.Contains(letters, "a")
}

func (t *shipTurn) wrongPush(args []shellWord) string {
	const forced = "/ship and /steward never force-push, and delete no branch"
	var names []shellWord
	for i, w := range args {
		opt := strings.HasPrefix(w.text, "-")
		switch {
		case i > 0 && (args[i-1].text == "-o" || args[i-1].text == "--push-option"):
		case w.open || w.subst:
			return writeItOut
		case strings.HasPrefix(w.text, "--"):
			for _, p := range []string{"--for", "--mi", "--de", "--al", "--br", "--pru"} { // git takes shortened names
				if strings.HasPrefix(w.text, p) {
					return forced
				}
			}
		case opt && !strings.HasPrefix(w.text, "-o") && strings.ContainsAny(w.text, "fd"):
			return forced
		case !opt:
			names = append(names, w)
		}
	}
	if len(names) < 2 {
		return "in a turn of /ship or /steward, git push names the remote and the branch: git push origin BRANCH"
	}
	for _, n := range names[1:] {
		from, to, both := strings.Cut(n.text, ":")
		if strings.HasPrefix(from, "+") || both && from == "" {
			return forced
		}
		if !both {
			to = from
		}
		if to = strings.TrimPrefix(strings.TrimPrefix(to, "refs/"), "heads/"); slices.Contains(t.bases, to) {
			return "/ship and /steward never push to " + to + ", which the pull request is to be merged into"
		}
		if to == "HEAD" || to == "@" || to == "" {
			return "in a turn of /ship or /steward, git push names the branch: git push origin BRANCH"
		}
	}
	return ""
}
