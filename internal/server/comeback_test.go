package server

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// A finished subagent that its parent writes to works on, and its answer comes
// back: nobody heard of it before. Two messages at once are one turn.
func TestFinishedSubagentAnswersAgain(t *testing.T) {
	// Counted, not read from the turns' times: one can begin and end within a
	// tick of the clock, and the next begin in the same tick.
	var atWork atomic.Int32
	w, _ := unreadHarness(t, Options{}, func(req model.Request) *model.Response {
		if lastMessage(req) == "delegate" {
			return toolCall("c1", "task", map[string]any{"agent_id": "agt_test", "description": "count", "input": "CHILD"})
		}
		if strings.Contains(lastMessage(req), "which started you") {
			if atWork.Add(1) > 1 {
				t.Error("two turns of the subagent ran at once")
			}
			time.Sleep(50 * time.Millisecond)
			atWork.Add(-1)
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
}

// Two that both found a session idle, before either wrote, still start one
// turn: the second message goes to the turn of the first.
func TestTwoWhoFoundASessionIdle(t *testing.T) {
	begun, goOn := make(chan struct{}, 2), make(chan struct{})
	w, _ := unreadHarness(t, Options{}, func(req model.Request) *model.Response {
		if strings.HasPrefix(lastMessage(req), "count the") {
			begun <- struct{}{}
			<-goOn
		}
		return nil
	})
	ctx, e := context.Background(), w.srv.executor
	sid := w.session(interactive)
	w.quiet(sid)
	seen := func() *recipient {
		r := &recipient{Recipient: runtime.Recipient{Name: "count", SessionID: sid}}
		if err := e.lookAgain(ctx, r); err != nil || r.State != "idle" {
			t.Fatalf("%s, %v", r.State, err)
		}
		return r
	}
	first, second := seen(), seen()
	a, err := e.land(ctx, first, "", &runtime.SessionMessage{Text: "count the first", From: "ses_x"})
	if err != nil || a.status != "started" {
		t.Fatalf("%+v, %v", a, err)
	}
	<-begun
	b, err := e.land(ctx, second, "", &runtime.SessionMessage{Text: "count the second", From: "ses_x"})
	if err != nil || b.status != "queued" || b.taskID != a.taskID {
		t.Errorf("the second: %+v, %v", b, err)
	}
	if n := len(w.messageTurns(sid)); n != 1 {
		t.Errorf("%d turns at once", n)
	}
	close(goOn)
	w.quiet(sid)
}
