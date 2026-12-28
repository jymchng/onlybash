package runtime_test

import (
	"strings"
	"testing"
)

// Card #457: a level of /code-review was only the reasoning effort, and did
// nothing for a model without one.
func TestReviewDepth(t *testing.T) {
	r := newReviewRepo(t)
	marks := []string{"only what you are certain of", "the callers of what changed", "For each changed function, think", "until a pass finds nothing new", "it is not certain"}
	for cmd, want := range map[string][]string{
		"/code-review":        nil,
		"/code-review low":    marks[:1],
		"/code-review medium": nil,
		"/code-review high":   {marks[1], marks[4]},
		"/code-review xhigh":  {marks[1], marks[2], marks[4]},
		"/code-review max":    marks[2:],
	} {
		got := r.review(cmd).prompt
		for _, m := range marks {
			wanted := false
			for _, w := range want {
				wanted = wanted || w == m
			}
			if strings.Contains(got, m) != wanted {
				t.Errorf("%s: %q is there: %v", cmd, m, !wanted)
			}
		}
	}
	r.has(r.review("/security-review"), nil, marks)
}
