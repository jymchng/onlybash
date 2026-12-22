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
