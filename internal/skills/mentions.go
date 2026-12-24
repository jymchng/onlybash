package skills

import "strings"

// What the runtime adds at the end of a prompt for its "@file" mentions
// stands between these: a line for each file, an empty line, the contents.
const (
	MentionsOpen  = "\n\n<mentioned-files>\n"
	MentionsClose = "\n</mentioned-files>"
)

// cutMentions splits a prompt from what was added for its mentions. The first
// opening counts: a mentioned file may have one in its text.
func cutMentions(prompt string) (typed, added string) {
	if rest, ok := strings.CutSuffix(prompt, MentionsClose); ok {
		if typed, added, ok = strings.Cut(rest, MentionsOpen); ok {
			return typed, added
		}
	}
	return prompt, ""
}

// WithoutMentions is prompt without what was added for its mentions.
func WithoutMentions(prompt string) string {
	typed, _ := cutMentions(prompt)
	return typed
}

// Mentioned are the lines, one for each file mentioned in prompt, that the
// conversation shows in place of the contents.
func Mentioned(prompt string) []string {
	_, added := cutMentions(prompt)
	if added == "" {
		return nil
	}
	lines, _, _ := strings.Cut(added, "\n\n")
	return strings.Split(lines, "\n")
}
