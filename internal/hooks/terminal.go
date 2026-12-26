package hooks

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

// maxSequence bounds a hook's terminalSequence, in bytes.
const maxSequence = 4096

const (
	// shownText are characters that can be seen, and the joiner of an emoji. No
	// C0, C1 or bidi character is among them, so none ends the text early or
	// starts another sequence in it.
	shownText = `[\pL\pM\pN\pP\pS \x{200d}]*`
	// allowed is a bell or an OSC of these kinds, with all that may be in it.
	allowed = `\a|\x1b\](?:` +
		`[012];` + shownText + `|` + // titles
		// In ConEmu a number first is a command, and 9;7 starts a program. Only
		// the progress bar is one here; else the text says something first.
		`9;4(?:;[0-9;]*)?|9;[0-9]*[\pL\pM\pS\p{Ps}\p{Pi}\p{Pd} "'#%&(*,./:!?@]` + shownText + `|` +
		// Not what has kitty write an answer into the prompt: a question (p=?),
		// or a report of a click or of the end (a=report, c=1).
		`99;(?:(?:[defginostuw]=[A-Za-z0-9_+/=.,-]*|a=-?focus|p=(?:title|body|icon)):?)*;` + shownText + `|` +
		`777;notify;` + shownText + `)(?:\a|\x1b\\)`
)

// TerminalSequence takes a hook's terminalSequence apart. It is an allow list:
// a bell, or a title or notification (OSC 0, 1, 2, 9, 99, 777) that ends with
// BEL or ST and holds printable text only. Anything else, anywhere in it, and
// all of it is dropped (nil). Both the hook's runner and the terminal ask.
func TerminalSequence(s string) []string {
	if s == "" || len(s) > maxSequence || !utf8.ValidString(s) {
		return nil
	}
	out := regexp.MustCompile(allowed).FindAllString(s, -1)
	if strings.Join(out, "") != s {
		return nil
	}
	return out
}

// printed is what is read apart from an event's answer. A field of the wrong
// type stays empty, and the others are read all the same.
type printed struct {
	TerminalSequence, SystemMessage string
	HookSpecificOutput              map[string]any
}

// sequenceIn is the terminalSequence in what a hook printed, if it is allowed.
func sequenceIn(stdout string) string {
	var p printed
	_ = json.Unmarshal([]byte(stdout), &p)
	if TerminalSequence(p.TerminalSequence) == nil {
		return ""
	}
	return p.TerminalSequence
}

// asyncSaid is what an async hook has to say to the agent: additionalContext
// and systemMessage of the JSON object that it printed, alone or on a line of
// its own.
func asyncSaid(event, stdout string) string {
	for _, l := range append([]string{stdout}, strings.Split(stdout, "\n")...) {
		var p printed
		_ = json.Unmarshal([]byte(l), &p)
		more, _ := p.HookSpecificOutput["additionalContext"].(string)
		if name := p.HookSpecificOutput["hookEventName"]; name != nil && name != event {
			more = ""
		}
		if out := strings.TrimSpace(more + "\n" + p.SystemMessage); out != "" {
			return out
		}
	}
	return ""
}
