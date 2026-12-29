package termtext

import (
	"strings"
	"unicode"
)

// OneLine is s on one line without escape sequences, control characters and
// invisible ones.
func OneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, Filter(s))
	s, _ = Visible(s)
	return strings.Join(strings.Fields(s), " ")
}

// FirstWords makes a short name from a prompt. A name is in the terminal's title
// and in lists: a key in the prompt is not in it.
func FirstWords(prompt string) string {
	words := strings.Fields(HideKeys(OneLine(prompt)))
	title := strings.Join(words[:min(len(words), 6)], " ")
	if r := []rune(title); len(r) > 48 {
		title = string(r[:48]) + "…"
	}
	return title
}
