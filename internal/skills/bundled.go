package skills

import "strings"

// ScopeBundled is a skill that comes with OnlyBash. The runtime builds its
// prompt (internal/runtime/review.go), so there is no file to read. Only a
// person starts one: it is not listed to the model and costs no context.
const ScopeBundled Scope = "bundled"

// Names of the bundled skills.
const (
	CodeReview     = "code-review"
	Review         = "review" // Claude Code's alias of CodeReview
	SecurityReview = "security-review"
)

const reviewTarget = "[branch|commit|range|path]"

var bundled = []Skill{
	{Name: CodeReview, Description: "Review the Pending Changes for Bugs", ArgumentHint: "[low|medium|high|xhigh|max] [--fix] " + reviewTarget},
	{Name: Review, Description: "Same as /code-review", ArgumentHint: "[low|medium|high|xhigh|max] [--fix] " + reviewTarget},
	{Name: SecurityReview, Description: "Review the Pending Changes for Security Holes", ArgumentHint: reviewTarget},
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

// Typed is a prompt as the person typed it: "/name args" for one that the
// runtime turned into a skill's instructions, else the prompt itself, without
// the files it mentions.
func Typed(prompt string) string {
	prompt, _ = cutMentions(prompt)
	rest, ok := strings.CutPrefix(prompt, "<command-name>")
	name, rest, closed := strings.Cut(rest, "</command-name>\n")
	if !ok || !closed || !strings.HasPrefix(name, "/") || strings.ContainsAny(name, " \n") {
		return prompt
	}
	if args, ok := strings.CutPrefix(rest, "<command-args>"); ok {
		if args, _, ok = strings.Cut(args, "</command-args>\n"); ok {
			return name + " " + args
		}
	}
	return name
}
