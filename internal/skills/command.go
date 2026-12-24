package skills

import (
	"strings"
	"unicode"
)

// CutCommand splits "/name args" at the first white space.
func CutCommand(text string) (name, args string) {
	text = strings.TrimSpace(text)
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		return text[:i], strings.TrimSpace(text[i:])
	}
	return text, ""
}

// CommandName is the name in a prompt written as a command, "/name" or
// "/name args". As in Claude Code, a path (/var/log/syslog) and a word that
// starts with punctuation (/--) are ordinary text.
func CommandName(text string) (string, bool) {
	word, _ := CutCommand(text)
	name, ok := strings.CutPrefix(word, "/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return "", false
	}
	if r := []rune(name)[0]; !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return "", false
	}
	return name, true
}

// Invoked is the skill that a "/<name> [args]" prompt runs.
func Invoked(all []Skill, prompt string) (sk Skill, args string, ok bool) {
	word, args := CutCommand(prompt)
	name, ok := strings.CutPrefix(word, "/")
	if !ok {
		return sk, "", false
	}
	sk, ok = Find(all, name)
	return sk, args, ok && sk.UserInvocable && sk.Enabled()
}
