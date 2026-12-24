// Package frontmatter reads the YAML header of Markdown instruction files
// (skills, agents, rules, output styles) without a YAML dependency.
package frontmatter

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
)

// ErrMissing is Split's error for a document that has no frontmatter.
var ErrMissing = errors.New("missing YAML frontmatter (the file must start with ---)")

// Split separates YAML frontmatter from the body. It understands the subset
// SKILL.md files use: "key: value" lines, quoted values, folded (>) and
// literal (|) block scalars, and "- item" lists (joined with ", "). An
// inline [a, b] list is returned as written: see List. Values may go on in
// indented lines, and comments are no part of them.
func Split(doc string) (map[string]string, string, error) {
	doc = strings.TrimPrefix(doc, "\ufeff")
	doc = strings.ReplaceAll(doc, "\r\n", "\n")
	if !strings.HasPrefix(doc, "---\n") {
		return nil, "", ErrMissing
	}
	rest := doc[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, "", errors.New("unterminated YAML frontmatter")
	}
	front, body := rest[:end], rest[end+4:]
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = ""
	}
	meta := map[string]string{}
	// block is how the lines of a value belong together: ">" or "|" for a
	// block scalar, "-" for a list, "+" for text or a [list] that may go on.
	var key, block string
	var lines []string
	flush := func() {
		if key == "" {
			return
		}
		switch block {
		case "|":
			meta[key] = strings.Join(lines, "\n")
		case ">":
			meta[key] = strings.Join(lines, " ")
		default:
			var items []string
			for _, l := range lines {
				if l = unquote(Clean(l)); l != "" {
					items = append(items, l)
				}
			}
			meta[key] = strings.Join(items, ", ")
		}
		key, block, lines = "", "", nil
	}
	sc := bufio.NewScanner(strings.NewReader(front))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		item, isItem := strings.CutPrefix(trimmed, "- ")
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || trimmed == ""
		switch {
		case block == "-" && isItem: // a list need not be indented
			lines = append(lines, item)
			continue
		case indented && (block == "|" || block == ">"):
			lines = append(lines, trimmed)
			continue
		case block != "" && (indented || block == "+" && lines[0][0] == '[' && trimmed[0] == ']'):
			if len(lines) == 0 {
				lines = append(lines, trimmed)
			} else {
				lines[len(lines)-1] += "\n" + trimmed
			}
			continue
		}
		if indented || trimmed[0] == '#' {
			continue
		}
		flush()
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, v = unquote(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch head := Clean(v); {
		case head == "":
			block = "-" // a list may follow
		case (head[0] == '|' || head[0] == '>') && strings.Trim(head[1:], "+-123456789") == "":
			block = head[:1]
		default:
			block, lines = "+", []string{v}
		}
	}
	flush()
	return meta, body, sc.Err()
}

// Clean is a value as YAML reads it: on one line and without comments. A #
// begins one at the start or after a blank, but not in quotes.
func Clean(v string) string {
	list := strings.HasPrefix(v, "[")
	var b []byte
	var quote byte
	for i := 0; i < len(v); i++ {
		c, first := v[i], i == 0
		blank := first || strings.IndexByte(" \t\n", v[i-1]) >= 0
		switch {
		case quote == '"' && c == '\\' && i+1 < len(v), quote == '\'' && c == quote && strings.HasPrefix(v[i+1:], "'"):
			b = append(b, c)
			i++
			c = v[i]
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '#' && blank:
			for i+1 < len(v) && v[i+1] != '\n' {
				i++
			}
			b = bytes.TrimRight(b, " \t")
			continue
		case (c == '"' || c == '\'') && (first || list && (blank || v[i-1] == '[' || v[i-1] == ',')):
			quote = c
		}
		if c == '\n' {
			c = ' '
		}
		b = append(b, c)
	}
	return strings.TrimSpace(string(b))
}

// Bool reads a yes or no as Claude Code does; ok is false for anything else.
//
//go:noinline
func Bool(v string) (value, ok bool) {
	switch strings.ToLower(v) {
	case "true", "yes", "on", "1":
		return true, true
	case "false", "no", "off", "0":
		return false, true
	}
	return false, false
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		inner := v[1 : len(v)-1]
		if v[0] == '"' {
			inner = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n").Replace(inner)
		} else {
			inner = strings.ReplaceAll(inner, "''", "'")
		}
		return inner
	}
	return v
}

// List returns the items of a value that is an inline [a, "b"] list; any
// other value is one item. Commas in quotes or in a glob's {a,b} do not
// separate items.
func List(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if !strings.HasPrefix(v, "[") || !strings.HasSuffix(v, "]") {
		return []string{v}
	}
	v = v[1 : len(v)-1]
	var out []string
	add := func(item string) {
		if item = unquote(strings.TrimSpace(item)); item != "" {
			out = append(out, item)
		}
	}
	start, braces := 0, 0
	var quote byte
	for i := 0; i < len(v); i++ {
		switch c := v[i]; {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			braces++
		case c == '}':
			braces = max(0, braces-1)
		case c == ',' && braces == 0:
			add(v[start:i])
			start = i + 1
		}
	}
	add(v[start:])
	return out
}
