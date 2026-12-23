package server

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #196: two terminals send a prompt in one conversation at the same
// time. Both run, and the next turn must know both prompts and both answers.
func TestTwoPromptsAtOnceAreBothKept(t *testing.T) {
	for _, tc := range []struct{ name, last string }{{"first ends last", "first"}, {"second ends last", "second"}} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan string, 2)
			free := map[string]chan struct{}{"first": make(chan struct{}), "second": make(chan struct{})}
			var after string
			w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
				last := lastMessage(req)
				for name, ch := range free {
					if strings.Contains(last, name+" prompt") {
						started <- name
						select {
						case <-ch:
						case <-ctx.Done():
							return nil, ctx.Err()
						}
						return say(name + " answer")
					}
				}
				if strings.Contains(last, "what was said") {
					for _, m := range req.Messages {
						after += string(m.Role) + ": " + m.Content + "\n"
					}
				}
				return say("ok")
			})
			sid := w.session(interactive)
			ids := map[string]string{"first": w.mustSubmit(sid, "first prompt", interactive)}
			<-started
			ids["second"] = w.mustSubmit(sid, "second prompt", interactive)
			<-started
			other := map[string]string{"first": "second", "second": "first"}[tc.last]
			for _, name := range []string{other, tc.last} {
				close(free[name])
				if k := waitTask(t, w.srv, ids[name]); k.State != core.TaskCompleted {
					t.Fatalf("%s: %s %s", name, k.State, k.Error)
				}
			}
			w.quiet(sid)
			waitTask(t, w.srv, w.mustSubmit(sid, "what was said", interactive))
			at := -1
			for _, want := range []string{"first prompt", "first answer", "second prompt", "second answer"} {
				i := strings.Index(after, want)
				if i <= at || strings.Count(after, want) != 1 {
					t.Fatalf("%q missing, twice or out of order in:\n%s", want, after)
				}
				at = i
			}
		})
	}
}
