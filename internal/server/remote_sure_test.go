package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// losing lets a request to path through to the host and loses its answer, the
// first n times.
func (p *remotePair) losing(path string, n int32) *atomic.Int32 {
	var seen atomic.Int32
	b := p.front.h
	p.front.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, path) || seen.Add(1) > n {
			b.ServeHTTP(w, r)
			return
		}
		b.ServeHTTP(httptest.NewRecorder(), r)
		panic(http.ErrAbortHandler) // the connection ends without an answer
	})
	return &seen
}

func quickRepeats(t *testing.T, all time.Duration) {
	f, p := sureFor, surePause
	sureFor, surePause = all, 20*time.Millisecond
	t.Cleanup(func() { sureFor, surePause = f, p })
}

// The network goes after the request has reached the host and before its answer
// is back: the session and the message are there once, and here it is known.
func TestAnswerLostOnTheWay(t *testing.T) {
	quickRepeats(t, 10*time.Second)
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "first done"}, {Text: "answer"}, {Text: "one too many"}})
	ctx := context.Background()
	spawns, tasks := p.losing("/v1/remote/spawn", 2), p.losing("/tasks", 2)
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: true, ToolCallID: "call_1", Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p.notices(t, 1)
	waitFor(t, "mirror idle", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorIdle })
	m := &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}
	d, err := m.Send(ctx, "box:peer", "what did you find?")
	if err != nil || d.Status != "started" {
		t.Fatalf("%+v %v", d, err)
	}
	if got := p.notices(t, 1); !strings.Contains(got[0], "answer") {
		t.Errorf("notice %q", got)
	}
	if spawns.Load() != 3 || tasks.Load() != 3 {
		t.Errorf("sent %d and %d times", spawns.Load(), tasks.Load())
	}
	all, _ := p.b.Store.ListTasks(ctx, store.TaskFilter{})
	if len(all) != 2 {
		t.Errorf("%d turns on the host, want the first and the message", len(all))
	}
}

// The same for a message that joins a running turn.
func TestAnswerToAJoiningMessageIsLost(t *testing.T) {
	quickRepeats(t, 10*time.Second)
	p := newRemotePair(t, nil, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 3"}`}}},
		{Text: "done"}, {Text: "one too many"},
	})
	ctx := context.Background()
	posts := p.losing("/messages", 2)
	if _, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: true, ToolCallID: "call_1", Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn runs", func() bool {
		all, _ := p.b.Store.ListTasks(ctx, store.TaskFilter{})
		return len(all) == 1 && all[0].State == core.TaskRunning
	})
	time.Sleep(200 * time.Millisecond)
	m := &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}
	d, err := m.Send(ctx, "box:peer", "also check the logs")
	if err != nil || d.Status != "queued" || posts.Load() != 3 {
		t.Fatalf("%+v %v, sent %d times", d, err, posts.Load())
	}
	p.notices(t, 1)
	all, _ := p.b.Store.ListTasks(ctx, store.TaskFilter{})
	if len(all) != 1 {
		t.Fatalf("%d turns on the host, want one", len(all))
	}
	tr, err := client.New(p.hosts["box"].URL, client.WithToken(tokenB)).Transcript(ctx, all[0].SessionID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(tr["entries"])
	var entries []struct{ Content string } // "shown" has the text once more
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		n += strings.Count(e.Content, "also check the logs")
	}
	if n != 1 {
		t.Errorf("the message is there %d times: %s", n, raw)
	}
}

// No answer for the whole time says that it may have arrived; a host that is
// not there at all is said at once, since nothing can have started.
func TestNoAnswerAtAll(t *testing.T) {
	quickRepeats(t, 300*time.Millisecond)
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "done"}})
	p.losing("/v1/remote/spawn", 1<<30)
	req := runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", ToolCallID: "call_1", ProjectDir: t.TempDir()}
	_, err := p.sp.Spawn(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "may have arrived") || !strings.Contains(err.Error(), "onlybash attach box:NAME") {
		t.Fatal(err)
	}
}
