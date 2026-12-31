package core

import (
	"strconv"
	"strings"
)

// MetaFileMentions is the task metadata key with the "@file" mentions, one
// path per line without its @, that a person typed in the prompt. The runtime
// adds those files to it. Like MetaNamedFiles, only the client a person types
// in sets it.
const MetaFileMentions = "file_mentions"

// MetaMentionsOff ("true") makes the runtime name the mentioned files and add
// none of them.
const MetaMentionsOff = "file_mentions_off"

// MetaBrowser ("true") marks a turn that a person started from the browser UI:
// a terminal that shows the conversation follows it.
const MetaBrowser = "from_browser"

// MetaDescribe ("true") asks for what a script reads from onlybash -p: the
// turn's task.started says what it has (its tools, MCP servers, plugins, …),
// its last event what each model used.
const MetaDescribe = "describe"

// MetaAside ("true") keeps the turn's last request for a question beside the
// conversation (POST /v1/sessions/{id}/aside).
const MetaAside = "aside"

// MetaAsideOf names the conversation that a question beside it, answered in a
// copy, belongs to: its cost counts there.
const MetaAsideOf = "aside_of"

// MetaTitle ("true") asks for a title of the conversation if it has none.
const MetaTitle = "title"

// MaxFileMentions is how many mentions of one prompt count, as in Claude Code.
const MaxFileMentions = 100

// MentionLines splits a mention of some lines of a file, "a.txt#10-20" or
// "a.txt#10", as Claude Code writes them. ok is false for any other: the "#"
// is a part of the name then. The numbers are as written, first may be after
// last.
func MentionLines(word string) (path string, first, last int, ok bool) {
	i := strings.LastIndexByte(word, '#')
	if i < 1 {
		return "", 0, 0, false
	}
	from, to, two := strings.Cut(word[i+1:], "-")
	if !two {
		to = from
	}
	for _, s := range []string{from, to} {
		if s == "" || strings.Trim(s, "0123456789") != "" {
			return "", 0, 0, false
		}
	}
	first, _ = strconv.Atoi(from) // the largest number, if it is too large
	last, _ = strconv.Atoi(to)
	return word[:i], first, last, true
}

// MetaPromptHost ("true") says that the program which runs onlybash -p answers
// permission prompts and the agent's questions, as a person at a terminal
// does. It holds for that one turn and its subagents.
const MetaPromptHost = "prompt_host"

// MetaEndUnread ("true") says that nobody reads the turn's answer but the
// client that started it, onlybash -p: when that has gone, the turn ends.
const MetaEndUnread = "end_unread"
