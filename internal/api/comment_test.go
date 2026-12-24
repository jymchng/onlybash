package api

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestTakesComment(t *testing.T) {
	q := core.Question{Question: "Run it?", Kind: core.QuestionPermission,
		Options: []core.QuestionOption{{Label: "Yes", Comment: true}, {Label: "Yes, always"}, {Label: "No", Comment: true}}}
	for answer, want := range map[string]bool{"Yes": true, "No": true, "Yes, always": false, "other": false} {
		if got := takesComment([]core.Question{q}, map[string]string{"Run it?": answer}); got != want {
			t.Errorf("%q: %v", answer, got)
		}
	}
	q.Kind = ""
	if takesComment([]core.Question{q}, map[string]string{"Run it?": "Yes"}) {
		t.Error("the agent's own question takes a comment")
	}
}
