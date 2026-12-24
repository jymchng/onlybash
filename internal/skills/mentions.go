package skills

import "strings"

// What the runtime adds at the end of a prompt for its "@file" mentions
// stands between these: a line for each file, an empty line, the contents.
const (
	MentionsOpen  = "\n\n<mentioned-files>\n"
	MentionsClose = "\n</mentioned-files>"
)

// CutMentions splits a prompt's transcript entry from what the runtime added
// for its mentions: files are the lines, one for each, that the conversation
// shows in place of the contents. added is the entry's mention_bytes. The
// marks alone prove nothing, as anyone can write them in a text; they count
// only in an entry of v0.8.166, which wrote no number.
func CutMentions(content string, added *int) (typed string, files []string) {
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
