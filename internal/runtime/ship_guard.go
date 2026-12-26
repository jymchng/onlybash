package runtime

import (
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// The patterns read a command as its words, each ended by a line break.
// \x01 marks a word that the shell changes.
var (
	shipPrograms = lazyregexp.New(`^(git|gh|glab)\n.`)
	// shipNoise is what may stand before the subcommand, and options whose
	// value could be taken for a word of the command.
	shipNoise = lazyregexp.New(`^git\n((-[Cc]|--git-dir|--work-tree|--namespace|--config-env)\n.*\n|-.*\n)+|\n(-R|--repo|-o|--push-option)\n.*`)
	shipAlias = lazyregexp.New(`(?i)^git\n(.*\n)*(-c\n?|--config-env[=\n]|config\n(.*\n)*)alias\.`)
	pushes    = lazyregexp.New(`^git\n(push|send-pack|commit)\n|^gh\npr\n(create|new)\n`)
	usesBase  = lazyregexp.New(`^git\n(push|checkout|switch)\n`)
	leaveWork = lazyregexp.New(`^git\n(stash|reset|checkout|add\n(.*\n)*(--all|--update|-[a-zA-Z]*[Au]|\.|:/|\*\x01?)|commit\n(.*\n)*(--all|-[^-mFCctuS\n]*a.*))\n`)
)

// shipRules find what no turn of /ship may run. git takes shortened names of
// options, hence --for for --force.
var shipRules = [...]struct {
	is  *lazyregexp.Regexp
	why string
}{
	{lazyregexp.New(`^(gh|glab)\n-.*\n.|^(git|gh|glab)\n(.*\x01|alias\n|(pr|mr)\n(-.*\n)*[^-\n].*\x01)|^git\npush\n(.*\n)*.*\x01|^(gh|glab)\napi\n(?s:.*(graphql|/reviews).*(--input|=@)|.*(--input|=@).*(graphql|/reviews))`),
		"in a turn of /ship or /steward, write commands of git and gh out: no aliases, no variables or $(…) in the subcommand or the branch, no fields from a file"},
	{lazyregexp.New(`^(gh|glab)\n((pr|mr)\n(-.*\n)*(merge|accept|approve|review\n(.*\n)*(--approve|-a))|api\n(?is:.*(/merges?\b|/git/refs|/approve\b|mergepullrequest|automerge|enqueuepullrequest|mergebranch|updaterefs?\b|event["']?\s*[:=]\s*["']?approve)))|^git\n(push|send-pack)\n(.*\n)*(--(for|mi|de|al|br|pru)|-[a-zA-Z]*[fd]|\+|:)`),
		"/ship and /steward never merge, approve, turn on auto-merge or force-push, and they delete no branch"},
	{lazyregexp.New(`^git\npush\n((-.*\n)*([^-].*\n(-.*\n)*)?$|(.*\n)*(.*:)?(HEAD|@)\n)`),
		"in a turn of /ship or /steward, git push names the remote and the branch: git push origin BRANCH"},
}

// refuse holds in every permission mode: no command of a turn of /ship or of
// a watch may merge, approve or force-push. It reads the commands of the line
// and those they run; what a program does by itself it cannot tell.
func (t *shipTurn) refuse(class permClass, line string) *toolResult {
	if t == nil || class != permExec {
		return nil
	}
	for _, c := range commandsInside(line) {
		text := ""
		for i, w := range c.words {
			part := strings.ReplaceAll(w.text, "\n", " ")
			changed := w.open || w.subst
			if i == 0 {
				if part = strings.TrimSuffix(programName(part), ".exe"); changed {
					part = "gh" // whichever it is
				}
			} else if changed {
				part += "\x01"
			}
			text += part + "\n"
		}
		if why := t.wrong(text); why != "" {
			r := errorResult("Nothing was run: %s. Do not look for another way; when it is needed, tell the person, who does it.", why)
			r.refused = true
			return &r
		}
	}
	return nil
}

func (t *shipTurn) wrong(text string) string {
	if !shipPrograms.MatchString(text) {
		return ""
	}
	if shipAlias.MatchString(text) {
		return shipRules[0].why
	}
	text = shipNoise.ReplaceAllStringFunc(text, func(found string) string {
		if strings.HasPrefix(found, "git\n") {
			return "git\n"
		}
		return ""
	})
	for i := range shipRules {
		if shipRules[i].is.MatchString(text) {
			return shipRules[i].why
		}
	}
	switch {
	case t.noPush != "" && pushes.MatchString(text):
		return "nothing is committed or pushed, because " + t.noPush
	case t.alone && leaveWork.MatchString(text):
		return "the person did not send this turn, and their own work may be in this folder. Name the files for git add and git commit; git stash, reset and checkout are refused"
	case usesBase.MatchString(text):
		to := strings.NewReplacer("refs/heads/", "", "heads/", "", ":", "\n").Replace(text)
		for _, b := range t.bases {
			if b != "" && strings.Contains(to, "\n"+b+"\n") {
				return "/ship and /steward leave " + b + " alone, which the pull request is to be merged into"
			}
		}
	}
	return ""
}
