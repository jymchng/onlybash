package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/fabric"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// endStore calls atEnd, once, just before a turn is stored as completed: the
// turn has read its notices for the last time, and to everybody it still runs.
type endStore struct {
	store.Store
	mu    sync.Mutex
	atEnd func(*core.Task)
	child bool // only of a subagent
}

func (s *endStore) CompareAndSwapTask(ctx context.Context, t *core.Task, from core.TaskState, v int64) error {
	s.mu.Lock()
	fn := s.atEnd
	if t.State != core.TaskCompleted || s.child && t.ParentTaskID == "" {
		fn = nil
	} else {
		s.atEnd = nil
	}
	s.mu.Unlock()
	if fn != nil {
		fn(t)
	}
	return s.Store.CompareAndSwapTask(ctx, t, from, v)
}

func (s *endStore) next(fn func(*core.Task)) {
	s.mu.Lock()
	s.atEnd = fn
	s.mu.Unlock()
}

// unreadHarness answers every request with "answer to" its last message.
func unreadHarness(t *testing.T, opts Options, fn func(req model.Request) *model.Response) (*wakeHarness, *endStore) {
	t.Helper()
	st := &endStore{Store: store.NewMemory()}
	opts.Store = st
	return newHarnessWith(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if fn != nil {
			if r := fn(req); r != nil {
				return r, nil
			}
		}
		return say("answer to " + lastMessage(req))
	}, opts), st
}

// messageTurns are the session's turns that a message started.
func (w *wakeHarness) messageTurns(sid string) (out []*core.Task) {
	w.t.Helper()
	all, err := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: sid})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, k := range all {
		if k.Metadata["message_from"] != "" {
			out = append(out, k)
		}
	}
	return out
}

func (w *wakeHarness) oneMessageTurn(sid string) *core.Task {
	w.t.Helper()
	eventually(w.t, "a turn for the message", func() bool {
		ts := w.messageTurns(sid)
		return len(ts) > 0 && ts[0].State.Terminal()
	})
	w.quiet(sid)
	ts := w.messageTurns(sid)
	if len(ts) != 1 {
		w.t.Fatalf("%d turns for the message", len(ts))
	}
	return ts[0]
}

// A message that comes when the turn has read its last ones starts a turn,
// whichever way it came, and --wait gets the answer of that turn.
func TestMessageAtTheEndOfATurn(t *testing.T) {
	t.Setenv("ONLYBASH_SOCKET_DIR", shortDir(t))
	w, st := unreadHarness(t, Options{ControlSockets: true}, nil)
	ctx := context.Background()
	sender := w.session(nil)
	from, err := w.srv.Store.GetSession(ctx, sender)
	if err != nil {
		t.Fatal(err)
	}
	m := &messenger{exec: w.srv.executor, task: w.tasks(sender)[0], session: from}

	t.Run("control socket", func(t *testing.T) {
		w.t = t
		sid := w.session(interactive)
		got := make(chan *ctlsock.Response, 1)
		st.next(func(*core.Task) {
			go func() {
				resp, err := ctlsock.Call(ctx, ctlsock.PathFor(sid), ctlsock.Request{Op: "send", Message: "are you there?", From: "codex", Wait: true, TimeoutSec: 15})
				if err != nil {
					t.Error(err)
				}
				got <- resp
			}()
			eventually(t, "message queued", func() bool { return w.srv.shells.NextMessage(sid) != nil })
		})
		first := w.mustSubmit(sid, "work", interactive)
		resp := <-got
		turn := w.oneMessageTurn(sid)
		if resp.Status != "queued" || resp.TaskID != turn.ID || resp.TaskID == first || !strings.Contains(resp.Output, "are you there?") {
			t.Fatalf("answer = %+v, turn %s", resp, turn.ID)
		}
		if turn.Metadata["message_from"] != "uds-peer:codex" || turn.Metadata[InteractiveKey] != "true" {
			t.Fatalf("metadata %v", turn.Metadata)
		}
	})

	t.Run("send_message", func(t *testing.T) {
		w.t = t
		sid := w.session(interactive)
		st.next(func(*core.Task) {
			for _, text := range []string{"first of two", "second of two"} {
				if d, err := m.Send(ctx, sid, text); err != nil || d.Status != "queued" {
					t.Errorf("send = %+v, %v", d, err)
				}
			}
		})
		w.mustSubmit(sid, "work", interactive)
		if turn := w.oneMessageTurn(sid); !strings.Contains(turn.Result, "first of two") || !strings.Contains(turn.Result, "second of two") || turn.Metadata["message_from"] != sender {
			t.Fatalf("turn = %+v", turn)
		}
	})

	// The sender saw a running turn, and it has ended completely meanwhile.
	t.Run("late sender", func(t *testing.T) {
		w.t = t
		sid := w.session(interactive)
		w.srv.executor.queueMessage(sid, &runtime.SessionMessage{Text: "too late", From: sender})
		if turn := w.oneMessageTurn(sid); !strings.Contains(turn.Result, "too late") {
			t.Fatalf("turn = %+v", turn)
		}
	})
}

// A message that the turn reads does not start another.
func TestMessageReadInTime(t *testing.T) {
	calls := make(chan func(), 1)
	w, _ := unreadHarness(t, Options{}, func(req model.Request) *model.Response {
		select {
		case fn := <-calls:
			fn()
		default:
		}
		return nil
	})
	sid := w.session(interactive)
	msg := &runtime.SessionMessage{Text: "in time", From: "ses_x"}
	calls <- func() { w.srv.executor.queueMessage(sid, msg) }
	id := w.mustSubmit(sid, "work", interactive)
	if got := waitTask(t, w.srv, id); !strings.Contains(got.Result, "in time") {
		t.Fatalf("result %q", got.Result)
	}
	w.quiet(sid)
	if turn, read := w.srv.shells.MessageTurn(msg); !read || turn != id {
		t.Errorf("read %v by %q, want %s", read, turn, id)
	}
	if n := len(w.messageTurns(sid)); n != 0 {
		t.Errorf("%d more turns", n)
	}
}

// Who waits for the answer to a message that the turn at work reads gets what
// that turn says after it, not what it said before.
func TestWaitForAMessageReadInTime(t *testing.T) {
	t.Setenv("ONLYBASH_SOCKET_DIR", shortDir(t))
	calls := make(chan func(), 1)
	w, _ := unreadHarness(t, Options{ControlSockets: true}, func(model.Request) *model.Response {
		select {
		case fn := <-calls:
			fn()
		default:
		}
		return nil
	})
	sid := w.session(interactive)
	got := make(chan *ctlsock.Response, 1)
	calls <- func() {
		go func() {
			resp, err := ctlsock.Call(context.Background(), ctlsock.PathFor(sid), ctlsock.Request{Op: "send", Message: "are you there?", From: "codex", Wait: true, TimeoutSec: 15})
			if err != nil {
				t.Error(err)
			}
			got <- resp
		}()
		eventually(t, "message queued", func() bool { return w.srv.shells.NextMessage(sid) != nil })
	}
	id := w.mustSubmit(sid, "work", interactive)
	if resp := <-got; resp == nil || resp.Status != "queued" || resp.TaskID != id || !strings.Contains(resp.Output, "are you there?") {
		t.Errorf("answer = %+v, want that of %s", resp, id)
	}
	if n := len(w.messageTurns(sid)); n != 0 {
		t.Errorf("%d more turns", n)
	}
}

// Who stops a turn does not see the session go on by itself; the next turn
// reads the message.
func TestMessageAfterAStoppedTurn(t *testing.T) {
	running := make(chan struct{}, 1)
	st := &endStore{Store: store.NewMemory()}
	w := newHarnessWith(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if lastMessage(req) == "long work" {
			running <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return say("answer to " + lastMessage(req))
	}, Options{Store: st})
	sid := w.session(interactive)
	id := w.mustSubmit(sid, "long work", interactive)
	<-running
	w.srv.executor.queueMessage(sid, &runtime.SessionMessage{Text: "for later", From: "ses_x"})
	w.srv.executor.Cancel(id)
	if got := waitTask(t, w.srv, id); got.State != core.TaskCancelled {
		t.Fatalf("state %s", got.State)
	}
	w.quiet(sid)
	eventually(t, "tries over", func() bool { return w.srv.turns.pending() == 0 })
	if n := len(w.messageTurns(sid)); n != 0 {
		t.Fatalf("%d turns after a stop", n)
	}
	id = w.mustSubmit(sid, "go on", interactive)
	if got := waitTask(t, w.srv, id); !strings.Contains(got.Result, "for later") {
		t.Fatalf("result %q", got.Result)
	}
}

// A subagent has no turn gate of its own while its parent runs it.
func TestMessageAtTheEndOfASubagent(t *testing.T) {
	w, st := unreadHarness(t, Options{}, func(req model.Request) *model.Response {
		if lastMessage(req) == "delegate" {
			return toolCall("c1", "task", map[string]any{"agent_id": "agt_test", "description": "d", "input": "CHILD"})
		}
		return nil
	})
	sid := w.session(interactive)
	child := make(chan string, 1)
	st.child = true
	st.next(func(k *core.Task) {
		w.srv.executor.queueMessage(k.SessionID, &runtime.SessionMessage{Text: "also this", From: "ses_x"})
		child <- k.SessionID
	})
	w.mustSubmit(sid, "delegate", interactive)
	if turn := w.oneMessageTurn(<-child); !strings.Contains(turn.Result, "also this") {
		t.Fatalf("turn = %+v", turn)
	}
}

// A machine that asked gets the answer of the turn that read its message.
func TestFabricMessageAtTheEndOfATurn(t *testing.T) {
	tr := fabric.NewMemoryTransport()
	t.Cleanup(func() { _ = tr.Close() })
	st := &endStore{Store: store.NewMemory()}
	fab, err := fabric.New(fabric.Config{MachineID: "machine-test", SharedTransport: tr}, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fab.Close() })
	w := newHarnessWith(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		return say("answer to " + lastMessage(req))
	}, Options{Store: st, Fabric: fab})
	seen := watch(t, tr, core.MachineSubject("machine-test"))
	sid := w.session(interactive)
	st.next(func(*core.Task) {
		for i := range 2 {
			w.srv.inbox.submit(context.Background(), &core.Message{ProtocolVersion: core.ProtocolVersion, MessageID: core.NewID(core.PrefixMessage), CorrelationID: fmt.Sprint("corr-", i),
				Source:      core.Party{SessionID: fmt.Sprint("ses_caller", i), MachineID: "machine-test"},
				Destination: core.Party{SessionID: sid}, Type: core.MsgTaskSubmit, Payload: map[string]any{"prompt": fmt.Sprint("count ", i)}, Timestamp: core.Now()}, "")
		}
	})
	w.mustSubmit(sid, "work", interactive)
	turn := w.oneMessageTurn(sid)
	eventually(t, "both answers", func() bool { return len(seen.ofType(core.MsgTaskCompleted)) >= 2 })
	time.Sleep(50 * time.Millisecond)
	done := seen.ofType(core.MsgTaskCompleted)
	if len(done) != 2 {
		t.Fatalf("%d answers", len(done))
	}
	for _, m := range done {
		if m.Payload["task_id"] != turn.ID {
			t.Errorf("%s was answered by %v, want the turn that read it, %s", m.CorrelationID, m.Payload["task_id"], turn.ID)
		}
	}
}
