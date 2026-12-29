package runtime_test

import (
	"cmp"
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// afterCall does something when the model has answered.
type afterCall struct {
	model.Provider
	do func()
}

func (p afterCall) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	defer p.do()
	return p.Provider.Complete(ctx, req)
}

// An agent or a person writes to a subagent while it gives its answer: its
// parent gets that answer and the one to the message. A command that ends then
// is no message, and a conversation has no parent.
func TestAnswerBeforeALateMessage(t *testing.T) {
	t.Parallel()
	const both = "main.go has 2 lines\n\nand 5 words"
	for name, c := range map[string]struct {
		parent, want string
		second       string
		late         func(r *runtime.Shells, session, task string)
	}{
		"an agent wrote": {"tsk_parent", both, "", func(r *runtime.Shells, session, _ string) {
			r.QueueMessage(session, &runtime.SessionMessage{Text: "count words, too"})
		}},
		"a person wrote": {"tsk_parent", both, "", func(r *runtime.Shells, session, task string) {
			r.PostUserMessage(session, runtime.UserMessage{TaskID: task, Text: "count words, too"})
		}},
		"the second repeats the first": {"tsk_parent", "Main.go has  2 lines\n\nand 5 words", "Main.go has  2 lines\n\nand 5 words", func(r *runtime.Shells, session, _ string) {
			r.QueueMessage(session, &runtime.SessionMessage{Text: "count words, too"})
		}},
		"news": {"tsk_parent", "and 5 words", "", func(r *runtime.Shells, session, _ string) { r.Notify(session, "a command ended") }},
		"a conversation": {"", "and 5 words", "", func(r *runtime.Shells, session, _ string) {
			r.QueueMessage(session, &runtime.SessionMessage{Text: "count words, too"})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newTestRun(t, textTurn("main.go has 2 lines", model.Usage{}), textTurn(cmp.Or(c.second, "and 5 words"), model.Usage{}))
			run.cfg.Shells, run.cfg.Task.ParentTaskID = runtime.NewShells(), c.parent
			said := false
			run.cfg.Provider = afterCall{run.script, func() {
				if !said { // the answer is there, the turn is not over
					said = true
					c.late(run.cfg.Shells, run.cfg.Session.ID, run.cfg.Task.ID)
				}
			}}
			res, err := run.engine.Run(context.Background(), run.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if res.Output != c.want {
				t.Errorf("%q, want %q", res.Output, c.want)
			}
		})
	}
}
