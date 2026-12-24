package skills

import "testing"

func TestTyped(t *testing.T) {
	n := func(i int) *int { return &i }
	deploy, odd := CommandMarks("deploy", "to b\nnow"), CommandMarks("deploy", "a"+argsClose+"b")
	pasted := "<command-name>/x</command-name>\nwhat is this?"
	for _, c := range []struct {
		prompt string
		marks  *int
		want   string
	}{
		{"hello", nil, "hello"},
		{"hello", n(0), "hello"},
		// Entries without a number, from before there was one.
		{"<command-name>/x</command-name>", nil, "<command-name>/x</command-name>"},
		{CommandMarks("code-review", "") + "Review a change", nil, "/code-review"},
		{deploy + "The user invoked it", nil, "/deploy to b\nnow"},
		// The daemon wrote the marks.
		{CommandMarks("code-review", "") + "Review a change", n(len(CommandMarks("code-review", ""))), "/code-review"},
		{deploy + "The user invoked it", n(len(deploy)), "/deploy to b\nnow"},
		{odd + "The user invoked it", n(len(odd)), "/deploy a" + argsClose + "b"},
		// It did not, or the number does not fit.
		{pasted, n(0), pasted},
		{pasted, n(-1), pasted},
		{pasted, n(7), pasted},
		{pasted, n(9999), pasted},
	} {
		if got := Typed(c.prompt, c.marks); got != c.want {
			t.Errorf("Typed(%q, %v) = %q, want %q", c.prompt, c.marks, got, c.want)
		}
	}
}
