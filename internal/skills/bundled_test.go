package skills

import "testing"

func TestTyped(t *testing.T) {
	for in, want := range map[string]string{
		"hello":                           "hello",
		"<command-name>/x</command-name>": "<command-name>/x</command-name>",
		"<command-name>/code-review</command-name>\nReview a change":                                        "/code-review",
		"<command-name>/deploy</command-name>\n<command-args>to b\nnow</command-args>\nThe user invoked it": "/deploy to b\nnow",
	} {
		if got := Typed(in); got != want {
			t.Errorf("Typed(%q) = %q, want %q", in, got, want)
		}
	}
}
