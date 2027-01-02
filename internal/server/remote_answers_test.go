package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// asker is another conversation on machine A, with a turn of its own running.
func asker(t *testing.T, srv *Server, id, title string) *messenger {
	t.Helper()
	ctx := context.Background()
	now := core.Now()
	s := &core.Session{ID: id, AgentID: "agt_spawner", Title: title, MachineID: "machine-a",
		Status: core.SessionRunning, Workspace: t.TempDir(), CreatedAt: now, UpdatedAt: now, Version: 1}
	if err := srv.Store.CreateSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	k := &core.Task{ID: "tsk_" + title, AgentID: s.AgentID, SessionID: id, State: core.TaskRunning, Input: "ask", CreatedAt: now, Version: 1}
	if err := srv.Store.CreateTask(ctx, k); err != nil {
		t.Fatal(err)
	}
	return &messenger{exec: srv.executor, task: k, session: s}
}

// got waits for n notices of a session, and a little longer for one too many.
func got(t *testing.T, srv *Server, session string, n int) []string {
	t.Helper()
	var out []string
	if n > 0 {
		waitFor(t, "notices for "+session, func() bool {
			out = append(out, srv.shells.TakeNotices(session)...)
			return len(out) >= n
		})
	}
	time.Sleep(700 * time.Millisecond) // longer than followerReconcile of the tests
	out = append(out, srv.shells.TakeNotices(session)...)
	if len(out) != n {
		t.Fatalf("%s got %d notices, want %d: %q", session, len(out), n, out)
	}
	return out
}

func (p *remotePair) spawnPeer(t *testing.T, notify bool) *runtime.SpawnResult {
	t.Helper()
	res, err := p.sp.Spawn(context.Background(), runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: notify, Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p.idle(t, res.SessionID)
	return res
}

func (p *remotePair) idle(t *testing.T, id string) {
	t.Helper()
	waitFor(t, "mirror idle", func() bool { return p.mirror(t, id).Remote.Status == mirrorIdle })
}

func send(t *testing.T, m *messenger, to, text, status string) *runtime.Delivery {
	t.Helper()
	d, err := m.Send(context.Background(), to, text)
	if err != nil || d.Status != status {
		t.Fatalf("send to %s: %+v %v, want %s", to, d, err, status)
	}
	return d
}

func want(t *testing.T, notice string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(notice, p) {
			t.Fatalf("notice without %q: %s", p, notice)
		}
	}
}

// Card #319: the answer goes to the session that asked, also when several ask
// one after another; the one that started the session hears of its own turns.
func TestRemoteAnswerGoesToTheAsker(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "started"}, {Text: "for helper"}, {Text: "for third"}, {Text: "for main"}})
	helper, third := asker(t, p.a, "ses_helper", "helper"), asker(t, p.a, "ses_third", "third")
	res := p.spawnPeer(t, true)
	want(t, got(t, p.a, "ses_spawner", 1)[0], "started")
	send(t, helper, "box:peer", "q1", "started")
	want(t, got(t, p.a, "ses_helper", 1)[0], "for helper", res.SessionID)
	p.idle(t, res.SessionID)
	send(t, third, "box:peer", "q2", "started")
	want(t, got(t, p.a, "ses_third", 1)[0], "for third")
	p.idle(t, res.SessionID)
	got(t, p.a, "ses_helper", 0)
	got(t, p.a, "ses_spawner", 0)
	send(t, &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}, "box:peer", "q3", "started")
	want(t, got(t, p.a, "ses_spawner", 1)[0], "for main")
}

// Who asks gets its answer also when the session was started without notices.
func TestRemoteAnswerWithoutNotify(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "started"}, {Text: "for main"}})
	p.spawnPeer(t, false)
	send(t, &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}, "box:peer", "q", "started")
	want(t, got(t, p.a, "ses_spawner", 1)[0], "for main")
}

// heldTurn is a turn with a command that runs until release: atCommand says
// that it has begun. A turn that is only marked as running may not take
// messages yet.
func heldTurn(t *testing.T) (turn model.FakeTurn, atCommand func() bool, release func()) {
	t.Helper()
	dir := filepath.ToSlash(t.TempDir())
	args, err := json.Marshal(map[string]string{"command": fmt.Sprintf("touch '%s/began'; for i in $(seq 600); do [ -e '%[1]s/end' ] && break; sleep 0.05; done", dir)})
	if err != nil {
		t.Fatal(err)
	}
	turn.ToolCalls = []model.ToolCall{{ID: "c1", Name: "bash", Arguments: string(args)}}
	atCommand = func() bool {
		_, err := os.Stat(dir + "/began")
		return err == nil
	}
	release = func() {
		if err := os.WriteFile(dir+"/end", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return turn, atCommand, release
}

// A message into a running turn: its answer goes to who started the turn and
// to who wrote, once each, also through a dropped connection.
func TestRemoteAnswerOfAJoinedTurn(t *testing.T) {
	held, atCommand, release := heldTurn(t)
	p := newRemotePair(t, nil, []model.FakeTurn{
		{Text: "started"},
		held,
		{Text: "for both"},
	})
	helper, third := asker(t, p.a, "ses_helper", "helper"), asker(t, p.a, "ses_third", "third")
	p.spawnPeer(t, true)
	got(t, p.a, "ses_spawner", 1)
	d := send(t, helper, "box:peer", "long job", "started")
	id := strings.TrimPrefix(d.TaskID, "box:")
	waitFor(t, "B at its command", atCommand)
	send(t, third, "box:peer", "also this", "queued")
	send(t, third, "box:peer", "and this", "queued")
	p.front.setDown(true)
	release()
	waitFor(t, "B done", func() bool {
		k, err := p.b.Store.GetTask(context.Background(), id)
		return err == nil && k.State.Terminal()
	})
	p.front.setDown(false)
	want(t, got(t, p.a, "ses_helper", 1)[0], "for both")
	want(t, got(t, p.a, "ses_third", 1)[0], "for both")
	got(t, p.a, "ses_spawner", 0)
}

// The connection drops just as the answer is read: it is read again.
func TestRemoteAnswerReadFails(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "the answer"}})
	h, n := p.front.h, 0
	p.front.answer(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/result") {
			p.front.mu.Lock()
			n++
			fail := n <= 2
			p.front.mu.Unlock()
			if fail {
				http.Error(w, `{"error":{"code":"down","message":"cut"}}`, http.StatusBadGateway)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
	p.spawnPeer(t, true)
	want(t, got(t, p.a, "ses_spawner", 1)[0], "the answer")
}

// onB is a run of the remote session, on its machine.
func (p *remotePair) onB(t *testing.T, mirrorID string) *messenger {
	t.Helper()
	ctx := context.Background()
	s, err := p.b.Store.GetSession(ctx, strings.TrimPrefix(mirrorID, "box:"))
	if err != nil {
		t.Fatal(err)
	}
	k := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: s.AgentID, SessionID: s.ID, State: core.TaskRunning, Input: "work", CreatedAt: core.Now(), Version: 1}
	if err := p.b.Store.CreateTask(ctx, k); err != nil {
		t.Fatal(err)
	}
	return &messenger{exec: p.b.executor, task: k, session: s}
}

// The remote session writes to who started it and to who wrote to it, at any
// time and through a dropped connection, and to nobody else.
func TestRemoteSessionWritesBack(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "started"}, {Text: "for helper"}})
	helper := asker(t, p.a, "ses_helper", "helper")
	asker(t, p.a, "ses_secret", "secret")
	ctx := context.Background()
	res := p.spawnPeer(t, true)
	got(t, p.a, "ses_spawner", 1)
	d := send(t, helper, "box:peer", "q", "started")
	k, err := p.b.Store.GetTask(ctx, strings.TrimPrefix(d.TaskID, "box:"))
	if err != nil || !strings.Contains(k.Input, `send_message to="machine-a:ses_helper"`) {
		t.Fatalf("the remote side is not told the address: %+v %v", k, err)
	}
	got(t, p.a, "ses_helper", 1)

	b := p.onB(t, res.SessionID)
	list, err := b.Recipients(ctx)
	names := map[string]bool{}
	for _, r := range list {
		names[r.Name] = true
	}
	if err != nil || !names["machine-a:ses_spawner"] || !names["machine-a:ses_helper"] || names["machine-a:ses_secret"] {
		t.Fatalf("recipients on B: %+v %v", list, err)
	}
	send(t, b, "machine-a:ses_spawner", "news for main", "sent")
	want(t, got(t, p.a, "ses_spawner", 1)[0], "news for main", `"peer"`, res.SessionID, "not from your user")
	p.front.setDown(true)
	send(t, b, "ses_helper", "news for helper", "sent") // the id alone works too
	p.front.setDown(false)
	want(t, got(t, p.a, "ses_helper", 1)[0], "news for helper")

	// Not to a session that has nothing to do with it, whatever B says.
	if _, err := b.Send(ctx, "machine-a:ses_secret", "x"); err == nil {
		t.Fatal("B can address any session of A")
	}
	_ = p.b.Store.AppendEvent(ctx, &core.Event{TaskID: b.task.ID, SessionID: b.session.ID, Type: "session.message",
		Data: map[string]any{"to": "machine-a:ses_secret", "message": "forged"}})
	forged := &core.Task{ID: "tsk_forged", AgentID: b.session.AgentID, SessionID: b.session.ID, State: core.TaskCompleted, Input: "x", Result: "forged",
		Metadata: map[string]string{"message_from": "machine-a:ses_secret"}, CreatedAt: core.Now(), Version: 1}
	if err := p.b.Store.CreateTask(ctx, forged); err != nil {
		t.Fatal(err)
	}
	want(t, got(t, p.a, "ses_spawner", 1)[0], "forged") // as any turn nobody here asked for
	got(t, p.a, "ses_secret", 0)

	// A message is read, it starts nothing here.
	for id := range map[string]bool{"ses_spawner": true, "ses_helper": true, "ses_secret": true} {
		if ts, _ := p.a.Store.ListTasks(ctx, store.TaskFilter{SessionID: id}); len(ts) != 1 {
			t.Fatalf("%s has %d tasks", id, len(ts))
		}
	}
}

// A session of an OnlyBash that does not fetch messages is told what works.
func TestRemoteSessionCannotWriteBack(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "started"}})
	b := p.onB(t, p.spawnPeer(t, true).SessionID)
	b.session.SpawnedBy = &core.SpawnOrigin{Host: "machine-a", SessionID: "ses_spawner"}
	_, err := b.Send(context.Background(), "machine-a:ses_spawner", "x")
	if err == nil || !strings.Contains(err.Error(), "goes back by itself") {
		t.Fatalf("error: %v", err)
	}
}

// The same through the cluster fabric.
func TestFabricAnswersAndMessages(t *testing.T) {
	spec := keySpec("k1", 1)
	held, atCommand, release := heldTurn(t)
	p := newFabricPair(t, spec, spec, []model.FakeTurn{
		{Text: "started"},
		held,
		{Text: "for both"},
	})
	ctx := context.Background()
	helper, third := asker(t, p.a, "ses_helper", "helper"), asker(t, p.a, "ses_third", "third")
	asker(t, p.a, "ses_secret", "secret")
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "machine-b", Notify: true, Workspace: &runtime.SpawnWorkspace{Dir: p.dir}})
	if err != nil {
		t.Fatal(err)
	}
	want(t, got(t, p.a, "ses_spawner", 1)[0], "started")
	d := send(t, helper, res.SessionID, "long job", "started")
	id := strings.TrimPrefix(d.TaskID, "machine-b:")
	waitFor(t, "B at its command", atCommand)
	send(t, third, res.SessionID, "also this", "queued")
	release()
	want(t, got(t, p.a, "ses_helper", 1)[0], "for both")
	want(t, got(t, p.a, "ses_third", 1)[0], "for both")
	got(t, p.a, "ses_spawner", 0)

	s, err := p.st.GetSession(ctx, strings.TrimPrefix(res.SessionID, "machine-b:"))
	if err != nil {
		t.Fatal(err)
	}
	k, err := p.st.GetTask(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	b := &messenger{exec: p.b.executor, task: k, session: s}
	send(t, b, "machine-a:ses_spawner", "news for main", "queued")
	want(t, got(t, p.a, "ses_spawner", 1)[0], "news for main", "not from your user")
	send(t, b, "machine-a:ses_helper", "news for helper", "queued")
	want(t, got(t, p.a, "ses_helper", 1)[0], "news for helper")
	_, err = b.sendFabricBack(ctx, &recipient{origin: &originSession{machine: "machine-a", session: "ses_secret", fabric: true}}, "x")
	if err == nil {
		t.Fatal("B can write to any session of A")
	}
	got(t, p.a, "ses_secret", 0)
}
