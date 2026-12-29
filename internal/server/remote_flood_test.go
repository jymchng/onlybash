package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

func quickFlood(t *testing.T, every, most time.Duration) {
	e, m := floodEvery, floodMost
	floodEvery, floodMost = every, most
	t.Cleanup(func() { floodEvery, floodMost = e, m })
}

// A host whose session starts one turn after the other is told of in a few
// notices, which count them and have the newest answers.
func TestTurnsWithoutEndArePutTogether(t *testing.T) {
	quickFlood(t, 2*time.Second, 4*time.Second)
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "first done"}})
	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: true, ToolCallID: "call_1", Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p.notices(t, 1)
	first, err := p.b.Store.ListTasks(ctx, store.TaskFilter{})
	if err != nil || len(first) != 1 {
		t.Fatalf("%d %v", len(first), err)
	}
	const turns = 150
	for i := range turns {
		k := *first[0]
		k.ID, k.State, k.Metadata = core.NewID(core.PrefixTask), core.TaskFailed, map[string]string{}
		k.Error, k.IdempotencyKey, k.CreatedAt = fmt.Sprintf("answer %d of itself", i+1), "", core.Now().Add(time.Duration(i)*time.Millisecond)
		if err := p.b.Store.CreateTask(ctx, &k); err != nil {
			t.Fatal(err)
		}
	}
	p.a.remote.follow("box")
	var got []string
	last := fmt.Sprintf("answer %d of itself", turns)
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end) && !strings.Contains(strings.Join(got, ""), last); time.Sleep(50 * time.Millisecond) {
		got = append(got, p.a.shells.TakeNotices("ses_spawner")...)
	}
	all := strings.Join(got, "\n")
	if !strings.Contains(all, last) {
		t.Fatalf("the newest answer did not come: %d notices, %s", len(got), all)
	}
	if len(got) > 20 {
		t.Errorf("%d notices for %d turns", len(got), turns)
	}
	if !strings.Contains(all, "goes on by itself") || !strings.Contains(all, " turns, put together") {
		t.Errorf("%s", all)
	}
	rows := 0
	events, _ := p.a.Store.ListEvents(ctx, "tsk_spawner", 0, 0)
	for _, ev := range events {
		if ev.Type == "session.notice_delivered" {
			rows++
		}
	}
	if rows > 21 {
		t.Errorf("%d rows on the screen", rows)
	}
	t.Logf("%d turns: %d notices, %d rows, %d bytes", turns, len(got), rows, len(all))
	_ = res
}

// The gate alone: how many come through, what is kept of the others, and that
// a question from here lets the answer through.
func TestNoticeGate(t *testing.T) {
	quickFlood(t, time.Hour, 4*time.Hour)
	g := &noticeGate{}
	mirror := &core.Session{ID: "ses_m", Title: "peer", Remote: &core.RemoteRef{Host: "box"}}
	told := make(chan *heldNotices, 10)
	send := func(kind string, n int) (through int) {
		for i := range n {
			if !g.hold("ses_1", "", mirror, fmt.Sprintf("%s %d", kind, i+1), map[string]any{"kind": kind}, func(h *heldNotices) { told <- h }) {
				through++
			}
		}
		return through
	}
	if n := send("", 100000); n != floodBurst {
		t.Errorf("%d came through", n)
	}
	send("message", 1)
	f := g.flows[noticeWay{"ses_1", "ses_m"}]
	if h := f.held; h == nil || h.turns != 100000-floodBurst || h.messages != 1 || len(h.newest) != floodNewest || cap(h.newest) > 8 || h.newest[2] != "message 1" {
		t.Fatalf("%+v", f.held)
	}
	select {
	case <-told:
		t.Fatal("told too early")
	default:
	}
	g.asked("ses_1", "ses_m")
	send("", 1)
	select {
	case h := <-told:
		if h.newest[len(h.newest)-1] != " 1" || countHeld(h.turns, h.messages) != "99991 turns and 1 message" {
			t.Errorf("%+v", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the answer that was asked for waits")
	}
	// Another session of the host has a flow of its own.
	other := &core.Session{ID: "ses_n"}
	if g.hold("ses_1", "", other, "x", map[string]any{}, nil) {
		t.Error("held for the noise of another session")
	}
	// It takes longer each time while it does not stop.
	quickFlood(t, 50*time.Millisecond, 100*time.Millisecond)
	f.pause, f.free, f.at = floodEvery, 0, time.Now()
	for i, want := range []time.Duration{50, 100, 100} {
		began := time.Now()
		send("", 1)
		<-told
		if took := time.Since(began); took < want*time.Millisecond*9/10 {
			t.Errorf("the notice %d came after %s", i+1, took)
		}
		f.free, f.at = -10, time.Now() // as if more had come all the while
	}
	g.close()
}
