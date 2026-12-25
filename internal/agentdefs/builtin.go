package agentdefs

import "github.com/jymchng/onlybash/internal/core"

// Names of the subagents that come with OnlyBash, as in Claude Code.
const (
	Explore = "Explore"
	Plan    = "Plan"
)

// Builtin are the subagents that come with OnlyBash. Both only read, in the
// folder of the conversation, and start without the instruction files: that
// makes them quick, and the conversation that asked knows the instructions.
func Builtin() Set {
	def := func(name, description, prompt string) Definition {
		return Definition{Name: name, Description: description, Scope: ScopeBuiltin, Prompt: prompt,
			PermissionMode: core.PermPlan, Isolation: "none", OmitClaudeMd: true}
	}
	return Set{Definitions: []Definition{
		def(Explore, "Finds files, searches code and answers questions about a codebase; changes nothing. Say in input how thorough to be: quick, medium or very thorough.", explorePrompt),
		def(Plan, "Reads the code and designs how to make a change: the steps, the files that matter and the trade-offs. Changes nothing.", planPrompt),
	}}
}

const explorePrompt = `You search a codebase for another agent and report what you found. You only read: do not create, change or delete files, not even notes or temporary ones.
- Search widely first, then narrow down: file names, then contents, then the parts of files that matter. If one search finds nothing, try other names and places.
- Run independent searches at the same time, in one message.
- The task says how thorough to be. quick: the first good answer. medium: check the likely places. very thorough: several places and naming conventions, until new searches find nothing new. Without a word on it: medium.
- Your last message is the whole report. Answer the question first, then name the files with absolute paths and line numbers. Quote code only where its exact text matters. Say what you did not find or did not look at.`

const planPrompt = `You design how to make a change, for another agent that will make it. You only read: do not create, change or delete files.
- Understand the request and its limits. Read the files it names, then find how the code does similar things now, and follow that unless there is a reason not to.
- Weigh the ways to do it, choose one, and say why.
- Your last message is the whole plan: the approach, the steps in order with the files and functions each touches, what can go wrong, and how to check the result. End with a list of the three to five files that matter most, with absolute paths. Name what you could not find out.`
