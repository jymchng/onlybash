// Package mentions finds the "@file" words in a prompt, for the terminal and
// for the browser UI.
package mentions

import (
	"runtime"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// Find are the words after an @ in text, each once, without quotes
// and the punctuation behind them. The @ starts a word: an e-mail address has
// none.
func Find(text string) []string {
	var out []string
	for i := 0; i < len(text) && len(out) < core.MaxFileMentions; {
		if strings.IndexByte(" \t\r\n", text[i]) >= 0 {
			i++
			continue
		}
		start := i
		for i < len(text) && strings.IndexByte("([{<", text[i]) >= 0 {
			i++
		}
		if i == len(text) || text[i] != '@' {
			if n := strings.IndexAny(text[start:], " \t\r\n"); n >= 0 {
				i = start + n
				continue
			}
			break
		}
		word, end := Word(text, i+1)
		if end < len(text) && text[end] == '#' { // behind quotes: @"my notes.txt"#10-20
			tail, at := Word(text, end)
			if _, _, _, ok := core.MentionLines(word + tail); ok {
				word, end = word+tail, at
			}
		}
		if word != "" && !strings.ContainsAny(word, "\n\x00") && !slices.Contains(out, word) {
			out = append(out, word)
		}
		i = max(end, i+1)
	}
	return out
}

// Word reads the word of s at i, without its quotes and backslashes, and
// returns where it ends. An unquoted one loses the punctuation behind it.
func Word(s string, i int) (string, int) {
	if i < len(s) && strings.IndexByte("'\"`", s[i]) >= 0 {
		var b strings.Builder
		q := s[i]
		for at := i + 1; ; {
			n := strings.IndexByte(s[at:], q)
			if n < 0 {
				break // an apostrophe, not a quote
			}
			b.WriteString(s[at : at+n])
			at += n + 1
			if q == '\'' && strings.HasPrefix(s[at:], `\''`) { // the shell's way to write '
				b.WriteByte('\'')
				at += 3
				continue
			}
			return b.String(), at
		}
	}
	var b strings.Builder
	at := i
	for ; at < len(s) && strings.IndexByte(" \t\r\n", s[at]) < 0; at++ {
		if s[at] == '\\' && runtime.GOOS != "windows" && at+1 < len(s) && s[at+1] != '\n' {
			at++
		}
		b.WriteByte(s[at])
	}
	return strings.TrimRight(b.String(), ".,;:?!)]}>'\"`"), at
}

// Written is how a text names a file so that Find reads its whole name: in
// quotes when a part of it could be taken for the end.
func Written(name string) string {
	if w, end := Word(name, 0); w == name && end == len(name) {
		return "@" + name
	}
	if !strings.Contains(name, `"`) {
		return `@"` + name + `"`
	}
	return "@'" + strings.ReplaceAll(name, "'", `'\''`) + "'" // as a shell has it
}
