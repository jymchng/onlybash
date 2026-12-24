package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Card #322: a session that a waiting conversation started ends: the person
// is told at once and the agent hears of it in a turn, as in Claude Code.
func TestSessionEndWakesItsSpawner(t *testing.T) {
	for _, mode := range []string{"", "queue"} {
		t.Run("notifySpawner "+mode, func(t *testing.T) {
			heard := make(chan string, 4)
			w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
				if s := lastMessage(req); strings.Contains(s, "finished its turn") || strings.Contains(s, "session has news") {
					for _, m := range req.Messages {
						if strings.Contains(m.Content, "finished its turn") {
							heard <- m.Content
							break
						}
					}
				}
				return say("done there")
			})
			if mode != "" {
				if err := config.SetSetting("notifySpawner", mode); err != nil {
					t.Fatal(err)
				}
			}
			notes := make(chan api.Notification, 64)
			prev := w.srv.executor.onChange
			w.srv.executor.onChange = func(n api.Notification) {
				if n.Type == "session.notice" {
					notes <- n
				}
				prev(n)
			}
			sid := w.session(interactive)
			ctx := context.Background()
			sess, _ := w.srv.Store.GetSession(ctx, sid)
			sp := &spawner{exec: w.srv.executor, task: w.tasks(sid)[0], session: sess}
			if _, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "scout", ProjectDir: t.TempDir(), Notify: true}); err != nil {
				t.Fatal(err)
			}
			// The terminal is told where to read the row, with no turn running.
			var n api.Notification
			select {
			case n = <-notes:
			case <-time.After(20 * time.Second):
				t.Fatal("no notification for the terminal")
			}
			ev, err := w.srv.Store.ListEvents(ctx, n.TaskID, n.Seq-1, 1)
			if err != nil || n.SessionID != sid || len(ev) != 1 || ev[0].Data["name"] != "scout" || (ev[0].Data["held"] == true) != (mode == "queue") {
				t.Fatalf("notice %+v %+v %v", n, ev, err)
			}
			w.clock.Advance(wakeGather)
			if mode == "queue" {
				time.Sleep(200 * time.Millisecond)
				if k := w.wakes(sid); len(k) != 0 {
					t.Fatalf("queue started a turn: %+v", k)
				}
				return
			}
			eventually(t, "wake", func() bool { k := w.wakes(sid); return len(k) == 1 && k[0].State == core.TaskCompleted })
			if s := <-heard; !strings.Contains(s, "done there") || w.wakes(sid)[0].Metadata[core.MetaWake] != core.WakeSession {
				t.Fatalf("the agent heard %q", s)
			}
		})
	}
}

// A session whose turn failed or was cancelled is not listed as running.
func TestFailedTurnEndsTheSession(t *testing.T) {
	started := make(chan struct{}, 1)
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if strings.Contains(lastMessage(req), "wait") {
			started <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return nil, errors.New("invalid api key")
	})
	status := func(sid string) core.SessionStatus {
		s, err := w.srv.Store.GetSession(context.Background(), sid)
		if err != nil {
			t.Fatal(err)
		}
		return s.Status
	}
	failed := w.mustSubmit("", "hello", interactive)
	sid := waitTask(t, w.srv, failed).SessionID
	eventually(t, "session not running after a failure", func() bool { return status(sid) == core.SessionStopped })
	w.quiet(sid)
	id := w.mustSubmit(sid, "wait", interactive)
	<-started
	if s := status(sid); s != core.SessionRunning {
		t.Fatalf("working session is %s", s)
	}
	w.srv.executor.Cancel(id)
	eventually(t, "session not running after a cancel", func() bool { return status(sid) == core.SessionStopped })
}

// The mirror keeps the times of the remote session's last turn.
func TestMirrorHasTheLastTurnsTimes(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "one"}, {Text: "two"}})
	res := p.spawnPeer(t, true)
	time.Sleep(1100 * time.Millisecond)
	d := send(t, &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}, "box:peer", "again", "started")
	id := strings.TrimPrefix(d.TaskID, "box:")
	waitFor(t, "second turn on the mirror", func() bool {
		r := p.mirror(t, res.SessionID).Remote
		return r.LastTaskID == id && r.LastTaskState == core.TaskCompleted
	})
	k, err := p.b.Store.GetTask(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if r := p.mirror(t, res.SessionID).Remote; !r.LastStarted.Equal(*k.StartedAt) || !r.LastFinished.Equal(*k.FinishedAt) {
		t.Fatalf("mirror %v to %v, host %v to %v", r.LastStarted, r.LastFinished, k.StartedAt, k.FinishedAt)
	}
}

// A turn that ends before the host's change stream is open is told at once,
// not at the next re-read of the mirrors.
func TestTurnThatEndsBeforeTheStreamIsTold(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "one"}})
	followerReconcile = time.Hour
	h := p.front.h
	p.front.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/events/stream" { // opens only when the turn is over
			for r.Context().Err() == nil {
				ts, _ := p.b.Store.ListTasks(r.Context(), store.TaskFilter{SessionID: r.URL.Query().Get("session_id")})
				if len(ts) == 1 && ts[0].State.Terminal() {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		h.ServeHTTP(w, r)
	})
	res := p.spawnPeer(t, true)
	waitFor(t, "the end of the turn", func() bool { return len(p.mirror(t, res.SessionID).Remote.Notified) == 1 })
}
