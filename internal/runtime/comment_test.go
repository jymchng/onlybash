package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// commented runs one command in manual mode, asked of the conversation's
// person or, for a subagent, through PermissionAsk.
func commented(t *testing.T, subagent bool, option int, comment string) (tr *testRun, out *runtime.Result, asked core.Question) {
	t.Helper()
	tr = newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "touch b.txt"})),
		textTurn("went on", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	tr.cfg.Execution.PermissionMode = core.PermManual
	tr.cfg.Session = &core.Session{ID: "ses_comment"}
	tr.cfg.Modes = runtime.NewModes()
	ask := func(_ context.Context, qs []core.Question) (map[string]string, error) {
		asked = qs[0]
		return map[string]string{asked.Question: asked.Options[(option+len(asked.Options))%len(asked.Options)].Label, core.CommentAnswer: comment}, nil
	}
	if tr.cfg.Ask = ask; subagent {
		tr.cfg.Ask, tr.cfg.PermissionAsk = nil, ask
	}
	out, err := tr.engine.Run(context.Background(), tr.cfg)
	if err != nil {
		t.Fatal(err)
	}
	return tr, out, asked
}

func TestCommentWithAnAnswer(t *testing.T) {
	for _, subagent := range []bool{false, true} {
		tr, out, asked := commented(t, subagent, 0, "use tabs next time")
		if !asked.Options[0].Comment || asked.Options[1].Comment || !asked.Options[len(asked.Options)-1].Comment {
			t.Fatalf("which rows take a comment: %+v", asked.Options)
		}
		if out.Output != "went on" || !exists(tr, "b.txt") {
			t.Fatalf("yes: %q, ran %v", out.Output, exists(tr, "b.txt"))
		}
		if got := toolResults(tr.script.requests[1])[0]; !strings.Contains(got, `"exit_code":0`) || !strings.Contains(got, runtime.ApprovedComment+"use tabs next time") {
			t.Fatalf("yes: the model got %s", got)
		}

		tr, out, _ = commented(t, subagent, -1, "write c.txt instead")
		if exists(tr, "b.txt") || out.Output != "went on" {
			t.Fatalf("no with a reason: ran %v, ended with %q", exists(tr, "b.txt"), out.Output)
		}
		if got := toolResults(tr.script.requests[1])[0]; !strings.Contains(got, runtime.DeclinedComment+"write c.txt instead") || strings.Contains(got, "STOP") {
			t.Fatalf("no: the model got %s", got)
		}

		tr, _, _ = commented(t, subagent, -1, " ")
		if n := len(tr.script.requests); n != 1 || exists(tr, "b.txt") {
			t.Fatalf("no without a word: %d model calls", n)
		}
	}
}
