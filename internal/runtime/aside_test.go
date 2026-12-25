package runtime

import (
	"strings"
	"testing"
)

func TestSuggestionText(t *testing.T) {
	for in, want := range map[string]string{
		"run the tests":                       "run the tests",
		" \"run the tests\"\n":                "run the tests",
		"NONE":                                "",
		"none.":                               "",
		"":                                    "",
		"First this.\nThen that.":             "",
		strings.Repeat("a", 201):              "",
		"run \x1b]0;x\athe\u202e tests\u200b": "run ]0;xthe tests",
		"\"a\" and \"b":                       "\"a\" and \"b",
	} {
		if got := suggestion(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestClipRecap(t *testing.T) {
	if got := ClipRecap("One.\nTwo.\x1b[31m"); got != "One. Two.[31m" {
		t.Errorf("%q", got)
	}
	if got := []rune(ClipRecap(strings.Repeat("é ", 300))); len(got) > RecapMax || got[len(got)-1] != '…' {
		t.Errorf("%d characters: %q", len(got), string(got))
	}
}
