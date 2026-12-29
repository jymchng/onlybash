package server

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// A finished subagent that its parent writes to works on, and its answer comes
// back: nobody heard of it before. Two messages at once are one turn.
func TestFinishedSubagentAnswersAgain(t *testing.T) {
	w, _ := unreadHarness(t, Options{}, func(req model.Request) *model.Response {
		if lastMessage(req) == "delegate" {
			return toolCall("c1", "task", map[string]any{"agent_id": "agt_test", "description": "count", "input": "CHILD"})
		}
		return nil
	})
	ctx := context.Background()
	sid := w.session(interactive)
	id := w.mustSubmit(sid, "delegate", interactive)
	child := ""
	eventually(t, "the subagent is through", func() bool {
		all, _ := w.srv.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: id})
		if len(all) == 1 && all[0].State == core.TaskCompleted {
			child = all[0].SessionID
		}
		return child != "" && w.srv.shells.Awaited(sid) == 0
	})
	parent, err := w.srv.Store.GetSession(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	m := &messenger{exec: w.srv.executor, task: w.tasks(sid)[0], session: parent}
	var both sync.WaitGroup
	for _, text := range []string{"count the first", "count the second"} {
		both.Go(func() {
			if _, err := m.Send(ctx, child, text); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	told := ""
	eventually(t, "the parent hears both", func() bool {
		told += strings.Join(w.srv.shells.TakeNotices(sid), "\n")
		got := told
		for _, k := range w.tasks(sid) {
			got += k.Result
		}
		return strings.Contains(got, "count the first") && strings.Contains(got, "count the second")
	})
	w.quiet(child)
	turns := w.messageTurns(child)
	for _, k := range turns {
		for _, o := range turns {
			if k.ID != o.ID && !o.StartedAt.Before(*k.StartedAt) && o.StartedAt.Before(*k.FinishedAt) {
				t.Errorf("two turns of the subagent ran at once")
			}
		}
	}
}
