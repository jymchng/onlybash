// Package frontmatter reads the YAML header of Markdown instruction files
// (skills, rules) without a YAML dependency.
package frontmatter

import (
	"bufio"
	"errors"
	"strings"
)

// ErrMissing is Split's error for a document that has no frontmatter.
var ErrMissing = errors.New("missing YAML frontmatter (the file must start with ---)")

// Split separates YAML frontmatter from the body. It understands the subset
// SKILL.md files use: "key: value" lines, quoted values, folded (>) and
// literal (|) block scalars, and "- item" lists (joined with ", "). An
// inline [a, b] list is returned as written: see List.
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
	var key, block string // block is ">" or "|" while reading a block scalar
	var lines []string
	flush := func() {
		if key == "" {
			return
		}
		switch block {
		case "|":
			meta[key] = strings.Join(lines, "\n")
		case ">", "-":
			sep := " "
			if block == "-" {
				sep = ", "
			}
			meta[key] = strings.Join(lines, sep)
		}
		key, block, lines = "", "", nil
	}
	sc := bufio.NewScanner(strings.NewReader(front))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "- "); ok && block == "-" {
			lines = append(lines, unquote(strings.TrimSpace(v))) // a list need not be indented
			continue
		}
		if block != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || trimmed == "") {
			if block == "-" {
				if v, ok := strings.CutPrefix(trimmed, "- "); ok {
					lines = append(lines, unquote(v))
				}
				continue
			}
			lines = append(lines, trimmed)
			continue
		}
		flush()
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(line, " ") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case v == "|" || v == "|-" || v == "|+":
			key, block = k, "|"
		case v == ">" || v == ">-" || v == ">+":
			key, block = k, ">"
		case v == "":
			key, block = k, "-" // a list may follow
		default:
			meta[k] = unquote(v)
		}
	}
	flush()
	return meta, body, sc.Err()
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
