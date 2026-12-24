package frontmatter

import (
	"strings"
	"testing"
)

func TestSplitLists(t *testing.T) {
	t.Parallel()
	for name, doc := range map[string]string{
		"indented":     "---\npaths:\n  - \"a/**\"\n  - b/*.{ts,tsx}\ndescription: d\n---\nbody\n",
		"not indented": "---\npaths:\n- \"a/**\"\n- b/*.{ts,tsx}\ndescription: d\n---\nbody\n",
	} {
		meta, body, err := Split(doc)
		if err != nil || meta["paths"] != "a/**, b/*.{ts,tsx}" || meta["description"] != "d" || body != "body\n" {
			t.Errorf("%s: %q %q %v", name, meta, body, err)
		}
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                               "",
		"src/**/*.{ts,tsx}":              "src/**/*.{ts,tsx}",
		`["a, b/**", 'c''d', e/{f,g}.h]`: "a, b/**|c'd|e/{f,g}.h",
		"[]":                             "",
		"[ab]*.go":                       "[ab]*.go",
		`["unterminated, x]`:             `"unterminated, x`,
	} {
		if got := strings.Join(List(in), "|"); got != want {
			t.Errorf("List(%q) = %q, want %q", in, got, want)
		}
	}
}

// Card #418: comments, lines that go on and quotes, as YAML reads them.
func TestSplitValues(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"true # why":                     "true",
		"true\t# why":                    "true",
		"# why":                          "",
		"a#b":                            "a#b",
		"it's 'a # b":                    "it's 'a",
		`"a # b" # why`:                  "a # b",
		`"a \" # b"`:                     `a " # b`,
		"'it''s # b' # why":              "it's # b",
		"a, # why\n  b":                  "a, b",
		"\"a\n  # b\"":                   "a # b",
		"\n  true":                       "true",
		"[a, \"b # c\"] # why":           `[a, "b # c"]`,
		"[a, # why\n  'b, c',\n]":        "[a, 'b, c', ]",
		"[\n  a\n  ]":                    "[ a ]",
		"[a, b":                          "[a, b",
		"# why\n  - a # one\n  - \"b\"":  "a, b",
		"\n- a\n  c\n- b":                "a c, b",
		"> # why\n  a # b\n  c":          "a # b c",
		"|\n  a # b\n  c":                "a # b\nc",
		"Bash(git log --format='#%h' *)": "Bash(git log --format='#%h' *)",
	} {
		meta, body, err := Split("---\nkey: " + in + "\n'next': 1\n---\nbody # x")
		if err != nil || meta["key"] != want || meta["next"] != "1" || body != "body # x" {
			t.Errorf("%q: %q, want %q (next %q, %q %v)", in, meta["key"], want, meta["next"], body, err)
		}
	}
	if got := List("[a, 'b, c', ]"); strings.Join(got, "|") != "a|b, c" {
		t.Errorf("%q", got)
	}
}
