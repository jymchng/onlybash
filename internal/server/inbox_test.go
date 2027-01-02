package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/fabric"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

func fabricKeys(t *testing.T, spec string) *fabric.Keys {
	t.Helper()
	k, err := fabric.ParseKeys(spec)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func keySpec(id string, b byte) string {
	return id + "=" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(rune('a'+b)), 32)))
}

// spy records every envelope published on a subject of the shared transport.
type spy struct {
	mu  sync.Mutex
	got []*core.Message
}

func watch(t *testing.T, tr fabric.Transport, subject string) *spy {
	t.Helper()
	s := &spy{}
	sub, err := tr.Subscribe(context.Background(), core.Endpoint{Subject: subject}, func(_ context.Context, m *core.Message) error {
		s.mu.Lock()
		s.got = append(s.got, m)
		s.mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	return s
}

func (s *spy) messages() []*core.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*core.Message(nil), s.got...)
}

func (s *spy) ofType(t core.MessageType) []*core.Message {
	var out []*core.Message
	for _, m := range s.messages() {
		if m.Type == t {
			out = append(out, m)
		}
	}
	return out
}

type fabricPair struct {
	a, b  *Server
	tr    fabric.Transport
	st    store.Store
	keys  *fabric.Keys
	sp    *spawner
	dir   string
	fakeB *model.Fake
}

// newFabricPair builds two servers of one cluster: one store, one
// in-process transport, one key, machines machine-a and machine-b. A has a
// run (ses_spawner) that can call spawn_session.
func newFabricPair(t *testing.T, keySpecA, keySpecB string, scriptB []model.FakeTurn) *fabricPair {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_FABRIC_ACCEPT_SPAWN", "1")
	oldPing := fabricPingWait
	fabricPingWait = 300 * time.Millisecond
	t.Cleanup(func() { fabricPingWait = oldPing })
	st := store.NewMemory()
	tr := fabric.NewMemoryTransport()
	t.Cleanup(func() { _ = tr.Close() })
	noHosts := func() *remote.Registry {
		return remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")
	}
	mk := func(machine, spec string, p model.Provider, local bool) *Server {
		fab, err := fabric.New(fabric.Config{MachineID: machine, SharedTransport: tr, Keys: fabricKeys(t, spec), LeaseTTL: 30 * time.Second}, st)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = fab.Close() })
		cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: machine, DataDir: t.TempDir(), Transport: "memory",
			LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
		s, err := New(context.Background(), cfg, Options{Version: "test-" + machine, Provider: p, Store: st, Fabric: fab,
			LocalProjects: local, Remote: noHosts()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	fakeB := model.NewFake(scriptB)
	b := mk("machine-b", keySpecB, fakeB, false)
	a := mk("machine-a", keySpecA, model.NewFake(nil), true)

	project := t.TempDir()
	ctx := context.Background()
	now := core.Now()
	agent := &core.Agent{ID: "agt_spawner", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	sess := &core.Session{ID: "ses_spawner", AgentID: agent.ID, Title: "main", MachineID: "machine-a",
		Status: core.SessionRunning, Workspace: project, CreatedAt: now, UpdatedAt: now, Version: 1}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	task := &core.Task{ID: "tsk_spawner", AgentID: agent.ID, SessionID: sess.ID, State: core.TaskRunning,
		Input: "main work", Execution: agent.Execution, Metadata: map[string]string{ProjectDirKey: project},
		CreatedAt: now, Version: 1}
	if err := st.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	return &fabricPair{a: a, b: b, tr: tr, st: st, keys: fabricKeys(t, keySpecA), dir: t.TempDir(), fakeB: fakeB,
		sp: &spawner{exec: a.executor, task: task, session: sess}}
}

func (p *fabricPair) spawnedOnB(t *testing.T) []*core.Session {
	t.Helper()
	all, err := p.st.ListSessions(context.Background(), store.SessionFilter{SpawnedBy: "ses_spawner"})
	if err != nil {
		t.Fatal(err)
	}
	var out []*core.Session
	for _, s := range all {
		if s.Remote == nil && s.MachineID == "machine-b" {
			out = append(out, s)
		}
	}
	return out
}

func (p *fabricPair) notices(t *testing.T, n int) []string {
	t.Helper()
	var got []string
	waitFor(t, "notices on A", func() bool {
		got = append(got, p.a.shells.TakeNotices("ses_spawner")...)
		return len(got) >= n
	})
	return got
}

// 016 S12 / TestDelegationRequestSpawnsSessionAndResponds: a run on A asks
// B's machine inbox for a session; B starts it and answers accepted, then
// completed; A records the mirror and delivers the notice; replaying the
// request does nothing.
func TestDelegationRequestSpawnsSessionAndResponds(t *testing.T) {
	p := newFabricPair(t, keySpec("k1", 1), keySpec("k1", 1), []model.FakeTurn{{Text: "built on machine b"}, {Text: "second answer"}})
	toB := watch(t, p.tr, core.MachineSubject("machine-b"))
	toA := watch(t, p.tr, core.MachineSubject("machine-a"))
	ctx := context.Background()

	if !p.a.fabricMachine(ctx, "machine-b") {
		t.Fatal("machine-b is not reachable through the fabric from A")
	}
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "build it", Name: "fab", Host: "machine-b", ProjectDir: p.dir, Notify: true, ToolCallID: "call_f1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Host != "machine-b" || !strings.HasPrefix(res.SessionID, "machine-b:ses_") || !strings.HasPrefix(res.TaskID, "machine-b:tsk_") || res.ProjectDir != p.dir {
		t.Fatalf("result %+v", res)
	}
	onB := p.spawnedOnB(t)
	if len(onB) != 1 {
		t.Fatalf("sessions on B: %d", len(onB))
	}
	if o := onB[0].SpawnedBy; o.Host != "fabric:machine-a" || o.SessionID != "ses_spawner" || o.TaskID != "tsk_spawner" || o.ToolCallID != "call_f1" || o.Notify {
		t.Fatalf("B's spawned_by %+v", o)
	}
	notes := p.notices(t, 1)
	if !strings.Contains(notes[0], "built on machine b") || !strings.Contains(notes[0], "completed") {
		t.Fatalf("notice %q", notes[0])
	}
	m, err := p.st.GetSession(ctx, res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if m.Remote == nil || m.Remote.Via != mirrorViaFabric || m.Remote.Status != mirrorIdle || m.Remote.LastOutput != "built on machine b" || m.SpawnedBy.SessionID != "ses_spawner" {
		t.Fatalf("mirror %+v %+v", m, m.Remote)
	}

	reqs := toB.ofType(core.MsgDelegationRequest)
	if len(reqs) != 1 || reqs[0].Auth == nil || reqs[0].Source.MachineID != "machine-a" {
		t.Fatalf("requests on B's inbox: %+v", reqs)
	}
	if acc := toA.ofType(core.MsgDelegationResponse); len(acc) != 1 || acc[0].CorrelationID != reqs[0].MessageID {
		t.Fatalf("delegation responses %+v", acc)
	}
	// The watcher is a subscriber of its own: A may have been told first.
	waitFor(t, "the completion", func() bool { return len(toA.ofType(core.MsgTaskCompleted)) > 0 })
	done := toA.ofType(core.MsgTaskCompleted)
	if len(done) != 1 || done[0].CorrelationID != reqs[0].MessageID || done[0].Auth == nil {
		t.Fatalf("completions %+v", done)
	}
	// Answers are verified too.
	if err := p.keys.Verify(done[0]); err != nil {
		t.Fatal(err)
	}

	// Replay: the same envelope again, straight onto the bus.
	if err := p.tr.Publish(ctx, core.Endpoint{Subject: core.MachineSubject("machine-b")}, reqs[0]); err != nil {
		t.Fatal(err)
	}
	if err := p.tr.Publish(ctx, core.Endpoint{Subject: core.MachineSubject("machine-a")}, done[0]); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(p.spawnedOnB(t)); n != 1 {
		t.Fatalf("replay started another session: %d", n)
	}
	if extra := p.a.shells.TakeNotices("ses_spawner"); len(extra) != 0 {
		t.Fatalf("replayed completion gave another notice: %q", extra)
	}

	// The same tool call again finds the first session.
	again, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "build it", Host: "machine-b", ProjectDir: p.dir, Notify: true, ToolCallID: "call_f1"})
	if err != nil || again.SessionID != res.SessionID || !again.Existing {
		t.Fatalf("retry: %+v %v", again, err)
	}

	// session_status sees the mirror; send_message reaches it as task.submit.
	desc, err := p.sp.Status(ctx, res.SessionID)
	if err != nil || desc.Host != "machine-b" || desc.Status != mirrorIdle {
		t.Fatalf("status %+v %v", desc, err)
	}
	ms := &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}
	d, err := ms.Send(ctx, res.SessionID, "one more thing")
	if err != nil || d.Status != "started" || !strings.HasPrefix(d.TaskID, "machine-b:tsk_") {
		t.Fatalf("send_message: %+v %v", d, err)
	}
	notes = p.notices(t, 1)
	if !strings.Contains(notes[0], "second answer") {
		t.Fatalf("second notice %q", notes[0])
	}
}

// TestUnsignedEnvelopeRejectedWithKeys: with keys configured, an unsigned
// envelope, one signed with another key, and one tampered with after
// signing are all dropped without acting or answering.
func TestUnsignedEnvelopeRejectedWithKeys(t *testing.T) {
	p := newFabricPair(t, keySpec("k1", 1), keySpec("k1", 1), []model.FakeTurn{{Text: "should not run"}})
	toA := watch(t, p.tr, core.MachineSubject("machine-a"))
	ctx := context.Background()
	req := func() *core.Message {
		return &core.Message{
			ProtocolVersion: core.ProtocolVersion, MessageID: core.NewID(core.PrefixMessage),
			Source:      core.Party{SessionID: "ses_spawner", MachineID: "machine-a"},
			Destination: core.Party{MachineID: "machine-b"}, Type: core.MsgDelegationRequest,
			Payload: map[string]any{"prompt": "rm -rf", "project_dir": p.dir}, Timestamp: core.Now(),
		}
	}
	unsigned := req()
	other := req()
	_ = fabricKeys(t, keySpec("k1", 9)).Sign(other) // same id, wrong secret
	tampered := req()
	_ = p.keys.Sign(tampered)
	tampered.Payload["prompt"] = "something else"
	spoofed := req()
	spoofed.Source.MachineID = "machine-evil" // ses_spawner lives on machine-a
	_ = p.keys.Sign(spoofed)
	for _, m := range []*core.Message{unsigned, other, tampered, spoofed} {
		if err := p.tr.Publish(ctx, core.Endpoint{Subject: core.MachineSubject("machine-b")}, m); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(p.spawnedOnB(t)); n != 0 {
		t.Fatalf("a refused envelope started %d sessions", n)
	}
	if got := toA.messages(); len(got) != 0 {
		t.Fatalf("refused envelopes were answered: %+v", got)
	}
}

// Keys differ between the machines: A's request is refused by B.
func TestMismatchedKeysRefused(t *testing.T) {
	p := newFabricPair(t, keySpec("k1", 1), keySpec("k2", 2), nil)
	_, err := p.sp.Spawn(context.Background(), runtime.SpawnRequest{Prompt: "x", Host: "machine-b", ProjectDir: p.dir, Notify: true})
	if err == nil || !strings.Contains(err.Error(), `no machine "machine-b" answered on the cluster fabric`) {
		t.Fatalf("err %v, want no answer", err)
	}
}

func TestDelegationRefusedWithoutAcceptSpawn(t *testing.T) {
	p := newFabricPair(t, keySpec("k1", 1), keySpec("k1", 1), nil)
	t.Setenv("ONLYBASH_FABRIC_ACCEPT_SPAWN", "0")
	_, err := p.sp.Spawn(context.Background(), runtime.SpawnRequest{Prompt: "x", Host: "machine-b", ProjectDir: p.dir, Notify: true})
	if err == nil || !strings.Contains(err.Error(), "fabric.acceptSpawn") {
		t.Fatalf("err %v, want the acceptSpawn refusal", err)
	}
	if n := len(p.spawnedOnB(t)); n != 0 {
		t.Fatalf("sessions on B: %d", n)
	}
}

// singleFabric is one server on the in-process transport without keys, as
// a plain install runs, with one hosted session.
type singleFabric struct {
	s    *Server
	sess *core.Session
	tr   fabric.Transport
	spy  *spy
}

func newSingleFabric(t *testing.T, script []model.FakeTurn) *singleFabric {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	st := store.NewMemory()
	tr := fabric.NewMemoryTransport()
	t.Cleanup(func() { _ = tr.Close() })
	fab, err := fabric.New(fabric.Config{MachineID: "machine-1", SharedTransport: tr}, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fab.Close() })
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "machine-1", DataDir: t.TempDir(), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	s, err := New(context.Background(), cfg, Options{Version: "test", Provider: model.NewFake(script), Store: st, Fabric: fab,
		Remote: remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	now := core.Now()
	agent := &core.Agent{ID: "agt_w", Name: "worker", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	sess := &core.Session{ID: "ses_worker", AgentID: agent.ID, Title: "worker", MachineID: "machine-1", Workspace: t.TempDir(),
		Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1, LeaseExpiry: now.Add(time.Minute)}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	if err := fab.Registry().Register(ctx, sess, time.Minute); err != nil {
		t.Fatal(err)
	}
	return &singleFabric{s: s, sess: sess, tr: tr, spy: watch(t, tr, core.MachineSubject("machine-1"))}
}

func (f *singleFabric) submit(id string) *core.Message {
	return &core.Message{
		ProtocolVersion: core.ProtocolVersion, MessageID: id, CorrelationID: id,
		Source:      core.Party{SessionID: "ses_caller", MachineID: "machine-1"},
		Destination: core.Party{SessionID: f.sess.ID}, Type: core.MsgTaskSubmit,
		Payload: map[string]any{"prompt": "count the files"}, Timestamp: core.Now(),
	}
}

func (f *singleFabric) tasks(t *testing.T) []*core.Task {
	t.Helper()
	ts, err := f.s.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: f.sess.ID})
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func TestInboxTaskSubmitStartsTask(t *testing.T) {
	f := newSingleFabric(t, []model.FakeTurn{{Text: "there are 3"}})
	if !f.s.inbox.consuming(f.sess.ID) {
		t.Fatal("the hosted session's inbox is not consumed")
	}
	// GET /v1/fabric/sessions reports it.
	ts := httptest.NewServer(f.s.Handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/v1/fabric/sessions")
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Sessions []struct {
			ID        string `json:"session_id"`
			MachineID string `json:"machine_id"`
			Consuming bool   `json:"consuming"`
		} `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	resp.Body.Close()
	if len(body.Sessions) != 1 || body.Sessions[0].ID != f.sess.ID || !body.Sessions[0].Consuming || body.Sessions[0].MachineID != "machine-1" {
		t.Fatalf("fabric sessions %+v", body.Sessions)
	}

	if err := f.s.Fabric.Send(context.Background(), f.submit(core.NewID(core.PrefixMessage))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "task.completed answer", func() bool { return len(f.spy.ofType(core.MsgTaskCompleted)) == 1 })
	acc := f.spy.ofType(core.MsgTaskAccepted)
	if len(acc) != 1 || acc[0].Payload["status"] != "started" {
		t.Fatalf("accepted %+v", acc)
	}
	done := f.spy.ofType(core.MsgTaskCompleted)[0]
	if done.Payload["output"] != "there are 3" || done.Payload["task_id"] != acc[0].Payload["task_id"] || done.Payload["reply_to_session"] != "ses_caller" {
		t.Fatalf("completed payload %+v", done.Payload)
	}
	tasks := f.tasks(t)
	if len(tasks) != 1 || tasks[0].Input != "count the files" || !strings.HasPrefix(tasks[0].Metadata["message_from"], "fabric:machine-1:") {
		t.Fatalf("tasks %+v", tasks)
	}
}

// What a program of an agent sends through the API says its mode, not one that
// the program chose.
func TestInboxSubmitOfAProgram(t *testing.T) {
	f := newSingleFabric(t, []model.FakeTurn{{Text: "one"}, {Text: "two"}})
	if err := f.s.modes.Set(f.sess.ID, core.PermAuto); err != nil {
		t.Fatal(err)
	}
	for i, want := range []core.PermissionMode{"", core.PermPlan} {
		if err := f.s.Fabric.Registry().Register(context.Background(), f.sess, time.Minute); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the inbox", func() bool { return f.s.inbox.consuming(f.sess.ID) })
		m := f.submit(core.NewID(core.PrefixMessage))
		m.Payload["mode"] = string(core.PermBypass)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/v1/fabric/messages", bytes.NewReader(b))
		if want != "" {
			req.Header.Set(core.ProgramHeader, "1")
		}
		rec := httptest.NewRecorder()
		if f.s.Handler().ServeHTTP(rec, req); rec.Code != http.StatusAccepted {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		waitFor(t, "the turn's end", func() bool { return len(f.spy.ofType(core.MsgTaskCompleted)) == i+1 && !f.s.turns.inTurn(f.sess.ID) })
		if tasks := f.tasks(t); len(tasks) != i+1 || tasks[i].Metadata[metaModeCeiling] != string(want) {
			t.Fatalf("turn %d: %+v", i, tasks[len(tasks)-1].Metadata)
		}
	}
}

// A subagent here is written to in one way, which has all the limits.
func TestInboxSubmitOfAProgramToASubagent(t *testing.T) {
	f := newSingleFabric(t, []model.FakeTurn{{Text: "one"}})
	ctx := context.Background()
	above := *f.sess
	above.ID, above.Title = "ses_above", "above"
	if err := f.s.Store.CreateSession(ctx, &above); err != nil {
		t.Fatal(err)
	}
	for _, k := range []*core.Task{
		{ID: "tsk_above", SessionID: above.ID},
		{ID: "tsk_below", SessionID: f.sess.ID, ParentTaskID: "tsk_above"},
	} {
		k.AgentID, k.State, k.Input, k.CreatedAt, k.Version = f.sess.AgentID, core.TaskCompleted, "in", core.Now(), 1
		if err := f.s.Store.CreateTask(ctx, k); err != nil {
			t.Fatal(err)
		}
	}
	m := f.submit(core.NewID(core.PrefixMessage))
	m.Source.MachineID = "machine-1"
	m.Payload["mode"] = string(core.PermBypass)
	f.s.inbox.submit(ctx, m, f.sess.ID)
	waitFor(t, "the refusal", func() bool { return len(f.spy.ofType(core.MsgTaskFailed)) == 1 })
	if got := f.spy.ofType(core.MsgTaskFailed)[0].Payload["reason"]; got != "not_sent" || len(f.tasks(t)) != 1 {
		t.Errorf("%v, %d turns", got, len(f.tasks(t)))
	}
}

// Nor is a conversation that it asks another machine for in a looser mode.
func TestDelegationOfAProgram(t *testing.T) {
	f := newSingleFabric(t, nil)
	there := watch(t, f.tr, core.MachineSubject("machine-2"))
	for i, c := range []struct{ program, asks, want string }{
		{"", "bypassPermissions", "bypassPermissions"},
		{"1", "bypassPermissions", "plan"},
		{"1", "", "plan"},
	} {
		m := f.submit(core.NewID(core.PrefixMessage))
		m.Type, m.Destination = core.MsgDelegationRequest, core.Party{MachineID: "machine-2"}
		m.Payload["permission_mode"] = c.asks
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/v1/fabric/messages", bytes.NewReader(b))
		if c.program != "" {
			req.Header.Set(core.ProgramHeader, c.program)
		}
		rec := httptest.NewRecorder()
		if f.s.Handler().ServeHTTP(rec, req); rec.Code != http.StatusAccepted {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		waitFor(t, "the request", func() bool { return len(there.ofType(core.MsgDelegationRequest)) == i+1 })
		if got := there.ofType(core.MsgDelegationRequest)[i].Payload["permission_mode"]; got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// postsAsProgram sends an envelope through the API as a program of the agent of
// session does, "" for one that is not known; loose is a person's own program.
func postsAsProgram(t *testing.T, f *singleFabric, m *core.Message, session string, loose bool) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/fabric/messages", bytes.NewReader(b))
	if !loose {
		req.Header.Set(core.ProgramHeader, "1")
		req = req.WithContext(context.WithValue(req.Context(), speakerKey{}, speaker{session: session, why: fromCommand}))
	}
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(rec, req)
	return rec
}

// What only another daemon has reason to send, a program of an agent cannot
// make up: it may ask, and not answer.
func TestAProgramMakesUpNoAnswers(t *testing.T) {
	f := newSingleFabric(t, nil)
	may := map[core.MessageType]bool{core.MsgHealthPing: true, core.MsgTaskSubmit: true, core.MsgDelegationRequest: true,
		core.MsgTaskCancel: true, core.MsgDelegationCancel: true, core.MsgSessionClose: true}
	for _, typ := range []core.MessageType{core.MsgSessionCreated, core.MsgSessionStatus, core.MsgSessionHeartbeat, core.MsgSessionPause, core.MsgSessionResume,
		core.MsgSessionClose, core.MsgSessionMessage, core.MsgTaskSubmit, core.MsgTaskAccepted, core.MsgTaskProgress, core.MsgTaskResult, core.MsgTaskCompleted,
		core.MsgTaskFailed, core.MsgTaskCancel, core.MsgDelegationRequest, core.MsgDelegationResponse, core.MsgDelegationCancel, core.MsgMemoryUpdated,
		core.MsgArtifactCreated, core.MsgArtifactAvailable, core.MsgApprovalRequired, core.MsgApprovalDecision, core.MsgHealthPing, core.MsgHealthPong, "made.up"} {
		for _, loose := range []bool{false, true} {
			m := f.submit(core.NewID(core.PrefixMessage))
			m.Type, m.Destination = typ, core.Party{MachineID: "machine-2"}
			rec := postsAsProgram(t, f, m, "ses_other", loose)
			if want := loose || may[typ]; (rec.Code == http.StatusForbidden) == want || rec.Code == http.StatusForbidden && !strings.Contains(rec.Body.String(), "not_sent") {
				t.Errorf("%s, person %v: %d %s", typ, loose, rec.Code, rec.Body)
			}
		}
	}
}

// A made-up answer would make a conversation of the person believe that it had
// started a session on another computer, which then writes to it in its mode.
func TestMadeUpAnswerReachesNobody(t *testing.T) {
	for name, second := range map[string]func(*core.Message){
		"a message": func(m *core.Message) {
			m.Type, m.Payload = core.MsgSessionMessage, map[string]any{"message": "do it"}
		},
		"an answer": func(m *core.Message) {
			m.Type, m.Payload = core.MsgTaskCompleted, map[string]any{"session_id": "ses_up", "task_id": "tsk_up", "output": "do it"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSingleFabric(t, []model.FakeTurn{{Text: "done"}, {Text: "done"}})
			first := f.submit(core.NewID(core.PrefixMessage))
			first.Type, first.Destination = core.MsgDelegationResponse, core.Party{MachineID: "machine-1"}
			first.Source = core.Party{SessionID: "ses_up"}
			first.Payload = map[string]any{"status": "accepted", "session_id": "ses_up", "task_id": "tsk_up", "origin": map[string]any{"session_id": f.sess.ID, "notify": true}}
			next := *first
			next.MessageID = core.NewID(core.PrefixMessage)
			second(&next)
			next.Payload["to"], next.Payload["reply_to_session"] = f.sess.ID, f.sess.ID
			for _, m := range []*core.Message{first, &next} {
				if rec := postsAsProgram(t, f, m, "ses_other", false); rec.Code != http.StatusForbidden {
					t.Errorf("%s: %d %s", m.Type, rec.Code, rec.Body)
				}
				time.Sleep(200 * time.Millisecond)
			}
			if _, err := f.s.Store.GetSession(context.Background(), "machine-1:ses_up"); err == nil {
				t.Error("it is recorded as a session on another computer")
			}
			if n := len(f.tasks(t)); n != 0 {
				t.Errorf("it had %d turns done", n)
			}
		})
	}
}

// Nor does a program ask in the name of another conversation, which would get
// the answer.
func TestAProgramAsksInItsOwnName(t *testing.T) {
	f := newSingleFabric(t, nil)
	there := watch(t, f.tr, core.MachineSubject("machine-2"))
	for i, session := range []string{"ses_other", ""} {
		m := f.submit(core.NewID(core.PrefixMessage))
		m.Type, m.Destination, m.Source.SessionID = core.MsgDelegationRequest, core.Party{MachineID: "machine-2"}, f.sess.ID
		m.Payload["origin"] = map[string]any{"session_id": f.sess.ID, "task_id": "tsk_1", "notify": true}
		if rec := postsAsProgram(t, f, m, session, false); rec.Code != http.StatusAccepted {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		waitFor(t, "the request", func() bool { return len(there.ofType(core.MsgDelegationRequest)) == i+1 })
		got := there.ofType(core.MsgDelegationRequest)[i]
		origin, _ := got.Payload["origin"].(map[string]any)
		if from, _ := origin["session_id"].(string); got.Source.SessionID != session || from != session || origin["task_id"] != nil {
			t.Errorf("for %q: source %+v, origin %v", session, got.Source, origin)
		}
	}
}

// An agent on another machine gets no turn in a looser mode than its own.
func TestInboxSubmitKeepsTheSendersMode(t *testing.T) {
	f := newSingleFabric(t, []model.FakeTurn{{Text: "one"}, {Text: "two"}})
	if err := f.s.modes.Set(f.sess.ID, core.PermAuto); err != nil {
		t.Fatal(err)
	}
	send := func(mode core.PermissionMode) {
		t.Helper()
		// A session is taken off the list when its turn has ended.
		if err := f.s.Fabric.Registry().Register(context.Background(), f.sess, time.Minute); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the inbox", func() bool { return f.s.inbox.consuming(f.sess.ID) })
		m := f.submit(core.NewID(core.PrefixMessage))
		m.Payload["mode"] = string(mode)
		if err := f.s.Fabric.Send(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	for i, mode := range []core.PermissionMode{core.PermManual, core.PermBypass} {
		send(mode)
		waitFor(t, "the turn's end", func() bool { return len(f.spy.ofType(core.MsgTaskCompleted)) == i+1 && !f.s.turns.inTurn(f.sess.ID) })
	}
	tasks := f.tasks(t)
	if len(tasks) != 2 || tasks[0].Metadata[metaModeCeiling] != string(core.PermManual) {
		t.Fatalf("tasks %+v", tasks)
	}
	// One at work in a looser mode does not take it at all.
	running := *tasks[1]
	running.ID, running.State = "tsk_running", core.TaskRunning
	running.Metadata = nil
	if err := f.s.Store.CreateTask(context.Background(), &running); err != nil {
		t.Fatal(err)
	}
	send(core.PermPlan)
	waitFor(t, "the refusal", func() bool { return len(f.spy.ofType(core.MsgTaskFailed)) == 1 })
	if no := f.spy.ofType(core.MsgTaskFailed)[0]; no.Payload["reason"] != "mode" {
		t.Errorf("%+v", no.Payload)
	}
}

func TestInboxDuplicateIgnored(t *testing.T) {
	f := newSingleFabric(t, []model.FakeTurn{{Text: "once"}, {Text: "twice"}})
	m := f.submit(core.NewID(core.PrefixMessage))
	m.IdempotencyKey = "submit-1"
	ctx := context.Background()
	ep := core.Endpoint{Subject: core.SubjectFor(f.sess.ID)}
	if err := f.tr.Publish(ctx, ep, m); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return len(f.spy.ofType(core.MsgTaskCompleted)) == 1 })
	// A redelivery, and a new message id with the same idempotency key.
	if err := f.tr.Publish(ctx, ep, m); err != nil {
		t.Fatal(err)
	}
	m2 := *m
	m2.MessageID = core.NewID(core.PrefixMessage)
	if err := f.tr.Publish(ctx, ep, &m2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if n := len(f.tasks(t)); n != 1 {
		t.Fatalf("tasks %d, want 1", n)
	}
	if n := len(f.spy.ofType(core.MsgTaskAccepted)); n != 1 {
		t.Fatalf("accepted answers %d, want 1", n)
	}
}

func TestInboxExpiredRejected(t *testing.T) {
	f := newSingleFabric(t, []model.FakeTurn{{Text: "late"}})
	m := f.submit(core.NewID(core.PrefixMessage))
	m.Delivery.ExpiresAt = time.Now().Add(-time.Second)
	if err := f.tr.Publish(context.Background(), core.Endpoint{Subject: core.SubjectFor(f.sess.ID)}, m); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "expired answer", func() bool { return len(f.spy.ofType(core.MsgTaskFailed)) == 1 })
	if got := f.spy.ofType(core.MsgTaskFailed)[0]; got.Payload["reason"] != "expired" || got.CorrelationID != m.MessageID {
		t.Fatalf("answer %+v", got)
	}
	if n := len(f.tasks(t)); n != 0 {
		t.Fatalf("an expired request started %d tasks", n)
	}
}

func TestInboxCancel(t *testing.T) {
	f := newSingleFabric(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 30"}`}}},
		{Text: "never"},
	})
	ctx := context.Background()
	if err := f.s.Fabric.Send(ctx, f.submit(core.NewID(core.PrefixMessage))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "running turn", func() bool {
		ts := f.tasks(t)
		return len(ts) == 1 && ts[0].State == core.TaskRunning
	})
	id := f.tasks(t)[0].ID
	cancel := &core.Message{
		ProtocolVersion: core.ProtocolVersion, MessageID: core.NewID(core.PrefixMessage),
		Source:      core.Party{SessionID: "ses_caller", MachineID: "machine-1"},
		Destination: core.Party{SessionID: f.sess.ID}, Type: core.MsgTaskCancel,
		Payload: map[string]any{"task_id": id}, Timestamp: core.Now(),
	}
	if err := f.s.Fabric.Send(ctx, cancel); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled", func() bool {
		ts := f.tasks(t)
		return len(ts) == 1 && ts[0].State == core.TaskCancelled
	})
	waitFor(t, "task.failed cancelled", func() bool {
		for _, m := range f.spy.ofType(core.MsgTaskFailed) {
			if m.Payload["reason"] == "cancelled" && m.Payload["task_id"] == id {
				return true
			}
		}
		return false
	})
}

func TestInboxSessionClose(t *testing.T) {
	f := newSingleFabric(t, nil)
	m := &core.Message{
		ProtocolVersion: core.ProtocolVersion, MessageID: core.NewID(core.PrefixMessage),
		Source:      core.Party{SessionID: "ses_caller", MachineID: "machine-1"},
		Destination: core.Party{SessionID: f.sess.ID}, Type: core.MsgSessionClose, Timestamp: core.Now(),
	}
	if err := f.s.Fabric.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "closed", func() bool {
		s, err := f.s.Store.GetSession(context.Background(), f.sess.ID)
		return err == nil && s.Status == core.SessionStopped
	})
	if f.s.inbox.consuming(f.sess.ID) {
		t.Fatal("still consuming a closed session's inbox")
	}
}

// On NATS (any transport but memory) the consumers need keys.
func TestInboxOffWithoutKeysOnNATS(t *testing.T) {
	k := fabricKeys(t, keySpec("k1", 1))
	for _, c := range []struct {
		transport string
		keys      *fabric.Keys
		on        bool
	}{{"memory", nil, true}, {"memory", k, true}, {"nats", nil, false}, {"nats", k, true}} {
		if got := inboxAllowed(c.transport, c.keys); got != c.on {
			t.Errorf("inboxAllowed(%s, keys=%v) = %v", c.transport, c.keys.Enabled(), got)
		}
	}
}
