package skills

import (
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// What the runtime adds at the end of a prompt for its "@file" mentions
// stands between these: a line for each file, an empty line, the contents.
const (
	MentionsOpen  = "\n\n<mentioned-files>\n"
	MentionsClose = "\n</mentioned-files>"
)

// ShownOf is what a person sees of a user entry: what the daemon wrote down
// (shown), else, for an entry of an older version, what its marks and numbers
// (mention_bytes, command_bytes) say.
func ShownOf(content string, shown *core.Shown, mentions, marks *int) core.Shown {
	if shown != nil {
		return *shown
	}
	content, files := cutMentions(content, mentions)
	return core.Shown{Text: typed(content, marks), Files: files}
}

// LooksMarked reports whether ShownOf would take content for more than what a
// person typed.
func LooksMarked(content string) bool {
	return strings.HasPrefix(content, commandOpen) || strings.HasSuffix(content, MentionsClose)
}

// cutMentions splits a prompt's transcript entry from what the runtime added
// for its mentions: files are the lines, one for each, that the conversation
// shows in place of the contents. added is the entry's mention_bytes. The
// marks alone prove nothing, as anyone can write them in a text; they count
// only in an entry without a number.
func cutMentions(content string, added *int) (typed string, files []string) {
	at := strings.Index(content, MentionsOpen)
	if added != nil {
		at = len(content) - *added
	}
	if at < 0 || at >= len(content) {
		return content, nil
	}
	block, ok := strings.CutPrefix(content[at:], MentionsOpen)
	if !ok || !strings.HasSuffix(block, MentionsClose) {
		return content, nil
	}
	lines, _, _ := strings.Cut(strings.TrimSuffix(block, MentionsClose), "\n\n")
	return content[:at], strings.Split(lines, "\n")
}
