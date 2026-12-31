package tui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The menus complete the word that ends at the caret. What stands behind the
// caret is text that was there before: it stays, whatever is chosen.

// aroundCaret is the prompt's line before and behind the caret.
func (m *model) aroundCaret() (before, after string) {
	rs := []rune(m.input.Value())
	at := min(m.input.Position(), len(rs))
	return string(rs[:at]), string(rs[at:])
}

// toSpace is text up to its first space.
func toSpace(text string) string {
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		return text[:i]
	}
	return text
}

// mentionToken is the mention that is typed at the caret, "" for none.
//
//go:noinline
func (m *model) mentionToken() string {
	before, _ := m.aroundCaret()
	token, _ := activeMention(before)
	return token
}

// openMention is mentionToken for the menu, which stays shut where the caret
// only passes through a mention that is there in full.
func (m *model) openMention() (token string, ok bool) {
	before, after := m.aroundCaret()
	if token, ok = activeMention(before); !ok || token[0] != '@' {
		return token, ok
	}
	if rest := toSpace(after); rest != "" {
		whole := strings.TrimRight(token+rest, ".,;:!?)")
		if slices.Contains(m.files, whole[1:]) || slices.ContainsFunc(m.mentionTargets(whole), func(t mention) bool { return t.Token == whole }) {
			return "", false
		}
	}
	return token, true
}

// commandAround reports that the caret is inside the name of a command that
// is there in full: there is nothing to complete.
func (m *model) commandAround() bool {
	before, after := m.aroundCaret()
	rest := toSpace(after)
	query, _, _, ok := slashToken(before, utf8.RuneCountInString(before))
	if rest == "" || !ok {
		return false
	}
	name := "/" + query + rest
	return slices.ContainsFunc(slashCommandsWith("", m.skillCmds...), func(c slashCommand) bool { return c.is(name) })
}

// takeMention puts chosen in the place of what is typed at the caret. An emoji
// needs no space behind it, and a path after /cd that goes on none either.
func (m *model) takeMention(chosen string) {
	before, after := m.aroundCaret()
	line := applyMention(before, chosen)
	rest := strings.TrimLeft(after, " \t")
	switch {
	case !strings.HasPrefix(before, cdPrefix):
		if strings.HasSuffix(line, " ") {
			after = rest
		}
	case strings.HasPrefix(rest, "/"):
		line, after = strings.TrimSuffix(line, "/"), rest
	case rest != "":
		after = " " + rest
	}
	m.editRow(line+after, utf8.RuneCountInString(line))
}
