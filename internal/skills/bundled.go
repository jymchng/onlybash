package skills

import "strings"

// ScopeBundled is a skill that comes with OnlyBash. The runtime builds its
// prompt (review.go and bundled.go in internal/runtime), so there is no file to read. Only a
// person starts one: it is not listed to the model and costs no context.
const ScopeBundled Scope = "bundled"

// Names of the bundled skills.
const (
	CodeReview     = "code-review"
	Review         = "review" // Claude Code's alias of CodeReview
	SecurityReview = "security-review"
	Simplify       = "simplify"
	Verify         = "verify"
	Run            = "run"
	FewerPrompts   = "fewer-permission-prompts"
	UpdateConfig   = "update-config"
	Loop           = "loop"
	StatusLine     = "statusline"
	Doctor         = "doctor"
	Batch          = "batch"
)

const (
	reviewTarget = "[pr|branch|commit|range|path]"
	reviewHint   = "[low|medium|high|xhigh|max] [--fix] [--comment] [--include-nits] [--include-pre-existing] [--max-findings n|all|default] [--stack] " + reviewTarget
)

var bundled = []Skill{
	{Name: CodeReview, Description: "Review the Pending Changes for Bugs", ArgumentHint: reviewHint},
	{Name: Review, Description: "Same as /code-review", ArgumentHint: reviewHint},
	{Name: SecurityReview, Description: "Review the Pending Changes for Security Holes", ArgumentHint: reviewTarget},
	{Name: Simplify, Description: "Clean Up the Pending Changes", ArgumentHint: reviewTarget},
	{Name: Verify, Description: "Run the App to See That a Change Works", ArgumentHint: "[what to check]"},
	{Name: Run, Description: "Start This Project's App and Use It", ArgumentHint: "[what to do]"},
	{Name: FewerPrompts, Description: "Allow the Harmless Commands You Are Asked About Most"},
	{Name: UpdateConfig, Description: "Change the Settings in Your Own Words", ArgumentHint: "[request]"},
	{Name: Loop, Description: "Repeat a Prompt While This Conversation Is Open", ArgumentHint: "[interval] [prompt]"},
	{Name: StatusLine, Description: "Write a Status Line in Your Own Words", ArgumentHint: "[what to show]"},
	{Name: Doctor, Description: "Check the Installation and Offer to Repair It", ArgumentHint: "[fix|prompt-audit [path]]"},
	{Name: Batch, Description: "Make a Large Change in Parts, Each by an Agent in Its Own Worktree", ArgumentHint: "<what to change>"},
}

// WithBundled adds the bundled skills to found. A skill of the person's own
// takes the place of the bundled one with its name; as in Claude Code, the
// alias /review then still runs the bundled review. overrides are the
// settings' skillOverrides; switching code-review off covers the alias.
func WithBundled(found []Skill, overrides map[string]string) []Skill {
	for _, s := range bundled {
		if _, own := Find(found, s.Name); own {
			continue
		}
		s.Scope, s.UserInvocable = ScopeBundled, true
		if overrides[s.Name] == ModeOff || s.Name == Review && overrides[CodeReview] == ModeOff {
			s.Mode = ModeOff
		}
		found = append(found, s)
	}
	return found
}

// CommandMarks is what the runtime puts before the instructions of "name args",
// tagged as Claude Code tags a skill command.
func CommandMarks(name, args string) string {
	marks := commandOpen + "/" + name + "</command-name>\n"
	if args != "" {
		marks += "<command-args>" + args + argsClose
	}
	return marks
}

const (
	commandOpen = "<command-name>"
	argsClose   = "</command-args>\n"
)

// typed is a prompt as the person typed it: "/name args" for one that starts
// with CommandMarks, else the prompt itself. marks is the entry's
// command_bytes: anyone can write the marks in a text, so they count alone only
// in an entry without a number. Files the prompt mentions are cut off before
// (cutMentions).
func typed(prompt string, marks *int) string {
	rest := prompt
	if marks != nil {
		if *marks < 0 || *marks > len(prompt) {
			return prompt
		}
		rest = prompt[:*marks]
	}
	rest, ok := strings.CutPrefix(rest, commandOpen)
	name, rest, closed := strings.Cut(rest, "</command-name>\n")
	if !ok || !closed || !strings.HasPrefix(name, "/") || strings.ContainsAny(name, " \n") {
		return prompt
	}
	if args, ok := strings.CutPrefix(rest, "<command-args>"); ok {
		if marks == nil {
			if args, _, ok = strings.Cut(args, argsClose); ok {
				return name + " " + args
			}
		} else if args, ok = strings.CutSuffix(args, argsClose); ok { // args may have the mark in them
			return name + " " + args
		}
	}
	return name
}
