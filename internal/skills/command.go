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

// maxStacked is how many skills one prompt loads: the first and five more, as
// in Claude Code.
const maxStacked = 6

// Typed are the skills that a prompt runs, with the text after them as the
// arguments of each: the one it starts with, and at the prompt of a terminal
// (md is the task's metadata) those that follow it directly. With
// --disable-slash-commands there are none.
func Typed(all []Skill, prompt string, md map[string]string) (list []Skill, args string) {
	if md["disable_skills"] == "true" {
		return nil, prompt
	}
	stacks := md["interactive"] == "true" && md["unattended"] != "true" && md["message_from"] == ""
	for args = prompt; len(list) < maxStacked; {
		sk, rest, ok := Invoked(all, args)
		if !ok || len(list) > 0 && !sk.stacks() {
			break
		}
		list, args = append(list, sk), rest
		if !stacks || !sk.stacks() {
			break
		}
	}
	return list, args
}

// stacks reports whether the skill can stand with others in a prompt. One in a
// subagent, a workflow and /loop take what follows as their own text, and so do
// the bundled ones that look for a target or a request in it.
func (s *Skill) stacks() bool {
	return !s.Fork && !s.Workflow && (s.Scope != ScopeBundled || s.Name == Run || s.Name == Verify)
}
