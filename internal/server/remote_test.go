package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Secrets of server A that must never reach server B (016 S9).
const (
	secretTokenA = "tok-a-0123456789-secret"
	secretKeyA   = "sk-a-provider-key-secret"
	tokenB       = "tok-b-for-box"
)

// flaky fronts server B: it records every request and can drop B off the
// network (503s, open streams cut).
type flaky struct {
	h    http.Handler
	down atomic.Bool

	mu     sync.Mutex
	gen    context.Context
	cancel context.CancelFunc
	seen   [][]byte
}

func newFlaky(h http.Handler) *flaky {
	f := &flaky{h: h}
	f.gen, f.cancel = context.WithCancel(context.Background())
	return f
}

func (f *flaky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	var hdr bytes.Buffer
	_ = r.Header.Write(&hdr)
	f.mu.Lock()
	f.seen = append(f.seen, []byte(r.Method+" "+r.URL.String()+"\n"+hdr.String()+"\n"+string(body)))
	gen, h := f.gen, f.h
	f.mu.Unlock()
	if f.down.Load() {
		http.Error(w, `{"error":{"code":"down","message":"host down"}}`, http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(gen, cancel)
	defer stop()
	h.ServeHTTP(w, r.WithContext(ctx))
}

// answer puts fn in front of B while requests go on.
func (f *flaky) answer(fn http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.h = fn
}

func (f *flaky) setDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down.Store(down)
	if down {
		f.cancel()
	} else {
		f.gen, f.cancel = context.WithCancel(context.Background())
	}
}

func (f *flaky) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.seen))
	for i, b := range f.seen {
		out[i] = string(b)
	}
	return out
}

type remotePair struct {
	a, b   *Server
	fakeB  *model.Fake
	sp     *spawner // a run on A
	front  *flaky
	hosts  map[string]config.RemoteHost
	aURL   string
	cancel func()
}

// newRemotePair builds server A (the per-user daemon) and server B (a
// shared server with its own token), with B reachable from A as "box".
func newRemotePair(t *testing.T, scriptA, scriptB []model.FakeTurn) *remotePair {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	oldMin, oldRec := followerMinBackoff, followerReconcile
	followerMinBackoff, followerReconcile = 50*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() { followerMinBackoff, followerReconcile = oldMin, oldRec })

	fakeB := model.NewFake(scriptB)
	cfgB := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "machine-b", DataDir: t.TempDir(), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1", APIToken: tokenB}
	b, err := New(context.Background(), cfgB, Options{Version: "test-b", Provider: fakeB,
		Remote: remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	front := newFlaky(b.Handler())
	tsB := httptest.NewServer(front)
	t.Cleanup(tsB.Close)

	p := &remotePair{b: b, fakeB: fakeB, front: front}
	p.hosts = map[string]config.RemoteHost{"box": {URL: tsB.URL, Token: tokenB, AllowSpawn: true, Description: "test builder"}}
	var mu sync.Mutex
	load := func() (map[string]config.RemoteHost, error) {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]config.RemoteHost{}
		for k, v := range p.hosts {
			out[k] = v
		}
		return out, nil
	}
	cfgA := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "machine-a", DataDir: t.TempDir(), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1", APIToken: secretTokenA, APIKey: secretKeyA}
	a, err := New(context.Background(), cfgA, Options{Version: "test-a", Provider: model.NewFake(scriptA), LocalProjects: true,
		Remote: remote.New(load, t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	tsA := httptest.NewServer(a.Handler())
	t.Cleanup(tsA.Close)
	p.a, p.aURL = a, tsA.URL

	project := t.TempDir()
	ctx := context.Background()
	now := core.Now()
	agent := &core.Agent{ID: "agt_spawner", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := a.Store.CreateAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	sess := &core.Session{ID: "ses_spawner", AgentID: agent.ID, Title: "main", MachineID: "machine-a",
		Status: core.SessionRunning, Workspace: project, CreatedAt: now, UpdatedAt: now, Version: 1}
	if err := a.Store.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	task := &core.Task{ID: "tsk_spawner", AgentID: agent.ID, SessionID: sess.ID, State: core.TaskRunning,
		Input: "main work", Execution: agent.Execution, Metadata: map[string]string{ProjectDirKey: project},
		CreatedAt: now, Version: 1}
	if err := a.Store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	p.sp = &spawner{exec: a.executor, task: task, session: sess}
	return p
}

func (p *remotePair) setHost(name string, h config.RemoteHost) { p.hosts[name] = h }

// markerRepo makes a repository with one commit holding marker.txt.
func markerRepo(t *testing.T, marker string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "init")
	return dir
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (p *remotePair) notices(t *testing.T, n int) []string {
	t.Helper()
	var got []string
	waitFor(t, "notices", func() bool {
		got = append(got, p.a.shells.TakeNotices("ses_spawner")...)
		return len(got) >= n
	})
	return got
}

func (p *remotePair) mirror(t *testing.T, id string) *core.Session {
	t.Helper()
	m, err := p.a.Store.GetSession(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// 016 S6: a remote spawn with a git workspace; B has the session (its
// spawned_by.host is A's machine), A has the mirror and gets the notice.
func TestRemoteSpawnCreatesSessionOnHost(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"cat marker.txt"}`}}},
		{Text: "built on box"},
	})
	repo := markerRepo(t, "from-git")
	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "build it", Name: "demo", Host: "box", Notify: true, ToolCallID: "call_r1",
		Workspace: &runtime.SpawnWorkspace{Git: &runtime.SpawnGitRepo{URL: repo, Ref: "main"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Host != "box" || !strings.HasPrefix(res.SessionID, "box:ses_") || !strings.HasPrefix(res.TaskID, "box:tsk_") {
		t.Fatalf("result: %+v", res)
	}
	remoteID := strings.TrimPrefix(res.SessionID, "box:")
	onB, err := p.b.Store.GetSession(ctx, remoteID)
	if err != nil {
		t.Fatal(err)
	}
	if onB.SpawnedBy == nil || onB.SpawnedBy.Host != "machine-a" || onB.SpawnedBy.SessionID != "ses_spawner" || onB.SpawnedBy.Notify {
		t.Fatalf("B's spawned_by: %+v", onB.SpawnedBy)
	}
	if b, err := os.ReadFile(filepath.Join(onB.Workspace, "marker.txt")); err != nil || string(b) != "from-git" {
		t.Fatalf("clone on B: %q %v (workspace %s)", b, err, onB.Workspace)
	}
	m := p.mirror(t, res.SessionID)
	if m.Remote == nil || m.Remote.Host != "box" || m.Remote.SessionID != remoteID || m.SpawnedBy.SessionID != "ses_spawner" || !m.Background {
		t.Fatalf("mirror: %+v %+v", m, m.Remote)
	}
	notes := p.notices(t, 1)
	if len(notes) != 1 || !strings.Contains(notes[0], `Session "demo"`) || !strings.Contains(notes[0], "built on box") || !strings.Contains(notes[0], res.SessionID) {
		t.Fatalf("notice: %v", notes)
	}
	waitFor(t, "mirror idle", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorIdle })
	// session_status reaches it, by host:name.
	st, err := p.sp.Status(ctx, "box:demo")
	if err != nil || st.Host != "box" || st.Status != "idle" || st.Tokens != 0 && st.Turns < 0 {
		t.Fatalf("status: %+v %v", st, err)
	}
	out, err := p.sp.Output(ctx, "box:demo", 10)
	if err != nil || out["last_result"] != "built on box" {
		t.Fatalf("output: %v %v", out, err)
	}
	list, _ := p.sp.List(ctx)
	if len(list) != 1 || list[0].Host != "box" {
		t.Fatalf("list: %+v", list)
	}
	// The spawn is listed by A's session API with ?spawned_by.
	got, _ := p.a.Store.ListSessions(ctx, store.SessionFilter{SpawnedBy: "ses_spawner"})
	if len(got) != 1 || got[0].ID != res.SessionID {
		t.Fatalf("spawned_by filter: %+v", got)
	}
}

// A retried tool call starts one session on B.
func TestRemoteSpawnIdempotent(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "ok"}})
	dir := t.TempDir()
	ctx := context.Background()
	req := runtime.SpawnRequest{Prompt: "p", Name: "one", Host: "box", ToolCallID: "call_same", Workspace: &runtime.SpawnWorkspace{Dir: dir}}
	first, err := p.sp.Spawn(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	// Lose the mirror (as if the first answer never arrived): B still
	// answers with the same session.
	if _, err := p.a.Store.PurgeSession(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	}
	again, err := p.sp.Spawn(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if again.SessionID != first.SessionID || !again.Existing {
		t.Fatalf("retry: %+v first %+v", again, first)
	}
	sessions, _ := p.b.Store.ListSessions(ctx, store.SessionFilter{SpawnedBy: "ses_spawner"})
	if len(sessions) != 1 {
		t.Fatalf("sessions on B: %d", len(sessions))
	}
}

// from_local sends this project's HEAD to B as a git bundle.
func TestRemoteSpawnBundleFromLocal(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "ok"}})
	repo := markerRepo(t, "from-bundle")
	p.sp.task.Metadata[ProjectDirKey] = repo
	if err := os.WriteFile(filepath.Join(repo, "wip.txt"), []byte("uncommitted"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "wip.txt").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "bundled", Host: "box",
		Workspace: &runtime.SpawnWorkspace{Git: &runtime.SpawnGitRepo{FromLocal: true, IncludeUncommitted: true}}})
	if err != nil {
		t.Fatal(err)
	}
	onB, err := p.b.Store.GetSession(ctx, strings.TrimPrefix(res.SessionID, "box:"))
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{"marker.txt": "from-bundle", "wip.txt": "uncommitted"} {
		if b, err := os.ReadFile(filepath.Join(onB.Workspace, file)); err != nil || string(b) != want {
			t.Fatalf("%s on B: %q %v", file, b, err)
		}
	}
	// The temporary branch is gone from A's repository.
	if out, _ := exec.Command("git", "-C", repo, "branch", "--list", "onlybash-uncommitted-*").CombinedOutput(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("temporary branch left: %s", out)
	}
	// Not a bundle: refused.
	if _, err := p.b.remote.AcceptBundle(ctx, strings.NewReader("not a bundle")); err == nil {
		t.Fatal("garbage accepted as a bundle")
	}
}

// 016 S7: B drops mid-turn → the mirror reads unreachable → B returns →
// one notice, no duplicate.
func TestFollowerCatchesUpAfterDisconnect(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 1"}`}}},
		{Text: "finished while you were away"},
	})
	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "away", Host: "box", Notify: true, Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p.front.setDown(true)
	waitFor(t, "mirror unreachable", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorUnreachable })
	remoteTask := strings.TrimPrefix(res.TaskID, "box:")
	waitFor(t, "B finishes", func() bool {
		tk, err := p.b.Store.GetTask(ctx, remoteTask)
		return err == nil && tk.State.Terminal()
	})
	if notes := p.a.shells.TakeNotices("ses_spawner"); len(notes) != 0 {
		t.Fatalf("notice while B was down: %v", notes)
	}
	p.front.setDown(false)
	notes := p.notices(t, 1)
	if !strings.Contains(notes[0], "finished while you were away") {
		t.Fatalf("notice: %v", notes)
	}
	// More refreshes (reconcile ticks, a reconnect) send nothing more.
	p.front.setDown(true)
	time.Sleep(200 * time.Millisecond)
	p.front.setDown(false)
	time.Sleep(1200 * time.Millisecond)
	if more := p.a.shells.TakeNotices("ses_spawner"); len(more) != 0 {
		t.Fatalf("duplicate notice: %v", more)
	}
	if m := p.mirror(t, res.SessionID); !contains(m.Remote.Notified, remoteTask) || m.Remote.Status != mirrorIdle {
		t.Fatalf("mirror: %+v", m.Remote)
	}
}

// 016 S8: send_message from A to B's session, idle and running; the
// answer comes back as a notice, not as a turn on A.
func TestSendMessageForwardsToRemote(t *testing.T) {
	flags := filepath.ToSlash(t.TempDir()) // in a command, in JSON
	runs, over := flags+"/runs", flags+"/over"
	p := newRemotePair(t, nil, []model.FakeTurn{
		{Text: "first done"},
		{Text: "answer to your message"},
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"touch ` + runs + `; while [ ! -e ` + over + ` ]; do sleep 0.05; done"}`}}},
		{Text: "third done"},
		{Text: "fourth done"},
	})
	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: true, Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p.notices(t, 1)
	m := &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}
	recips, err := m.Recipients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range recips {
		if r.Name == "box:peer" && r.Kind == "remote" {
			found = true
		}
	}
	if !found {
		t.Fatalf("recipients: %+v", recips)
	}
	waitFor(t, "mirror idle", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorIdle })
	d, err := m.Send(ctx, "box:peer", "what did you find?")
	if err != nil || d.Status != "started" || !strings.HasPrefix(d.TaskID, "box:") {
		t.Fatalf("idle send: %+v %v", d, err)
	}
	notes := p.notices(t, 1)
	if !strings.Contains(notes[0], "answer to your message") {
		t.Fatalf("reply notice: %v", notes)
	}
	tk, err := p.b.Store.GetTask(ctx, strings.TrimPrefix(d.TaskID, "box:"))
	if err != nil || tk.Metadata["message_from"] != "machine-a:ses_spawner" || !strings.Contains(tk.Input, "no need to reply with send_message") {
		t.Fatalf("B task: %+v %v", tk, err)
	}
	// No turn started on A for the reply.
	tasksA, _ := p.a.Store.ListTasks(ctx, store.TaskFilter{SessionID: "ses_spawner"})
	if len(tasksA) != 1 {
		t.Fatalf("A started %d tasks", len(tasksA)-1)
	}
	// Running: the message joins B's turn.
	waitFor(t, "mirror idle again", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorIdle })
	d, err = m.Send(ctx, res.SessionID, "start the long job")
	if err != nil || d.Status != "started" {
		t.Fatalf("second send: %+v %v", d, err)
	}
	remoteTask := strings.TrimPrefix(d.TaskID, "box:")
	// Not only RUNNING: a turn that still prepares takes no message, which then
	// gets a turn of its own.
	waitFor(t, "B runs the command", func() bool { _, err := os.Stat(runs); return err == nil })
	d, err = m.Send(ctx, "box:peer", "also check the logs")
	if err != nil || d.Status != "queued" {
		t.Fatalf("running send: %+v %v", d, err)
	}
	// In a looser mode than the sender's it cannot join: a turn of its own,
	// with the sender's mode as its limit, waits.
	if err := p.a.modes.Set("ses_spawner", core.PermManual); err != nil {
		t.Fatal(err)
	}
	d, err = m.Send(ctx, "box:peer", "and what I may not do myself")
	if err != nil || d.Status != "started" || d.TaskID == "box:"+remoteTask {
		t.Fatalf("send from a stricter mode: %+v %v", d, err)
	}
	if tk, err := p.b.Store.GetTask(ctx, strings.TrimPrefix(d.TaskID, "box:")); err != nil || tk.Metadata[metaModeCeiling] != string(core.PermManual) {
		t.Fatalf("its limit: %+v %v", tk, err)
	}
	if err := os.WriteFile(over, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p.notices(t, 2)
}

// 016 S9: no secret of A appears in any request B receives.
func TestRemoteSpawnSendsNoLocalSecrets(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "ok"}, {Text: "ok"}})
	ctx := context.Background()
	t.Setenv("ONLYBASH_API_KEY", secretKeyA)
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "s9", Host: "box", Notify: true, Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p.notices(t, 1)
	m := &messenger{exec: p.a.executor, task: p.sp.task, session: p.sp.session}
	if _, err := m.Send(ctx, res.SessionID, "hello"); err != nil {
		t.Fatal(err)
	}
	p.notices(t, 1)
	if _, err := p.sp.Output(ctx, "box:s9", 5); err != nil {
		t.Fatal(err)
	}
	reqs := p.front.requests()
	if len(reqs) < 5 {
		t.Fatalf("only %d requests reached B", len(reqs))
	}
	for _, r := range reqs {
		for _, secret := range []string{secretTokenA, secretKeyA} {
			if strings.Contains(r, secret) {
				t.Fatalf("A's secret reached B:\n%s", r)
			}
		}
		if !strings.Contains(r, "Authorization: Bearer "+tokenB) {
			t.Fatalf("request without B's token:\n%s", r)
		}
	}
	// Nor does B's token leak into what A shows the model.
	st, _ := p.sp.Status(ctx, res.SessionID)
	b, _ := json.Marshal(st)
	hosts, _ := json.Marshal(p.sp.Hosts(ctx, true))
	if strings.Contains(string(b)+string(hosts), tokenB) || strings.Contains(string(hosts), "http") {
		t.Fatalf("host details reached the model: %s %s", b, hosts)
	}
}

// 016 S10: A refuses a host without allowSpawn; B refuses when it does not
// accept spawns, and A reports B's reason.
func TestRemoteSpawnRefusals(t *testing.T) {
	p := newRemotePair(t, nil, nil)
	ctx := context.Background()
	h := p.hosts["box"]
	h.AllowSpawn = false
	p.setHost("nospawn", h)
	if _, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Host: "nospawn"}); err == nil || !strings.Contains(err.Error(), "allowSpawn") {
		t.Fatalf("allowSpawn: %v", err)
	}
	if _, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Host: "nowhere"}); err == nil || !strings.Contains(err.Error(), "box") {
		t.Fatalf("unknown host: %v", err)
	}
	bad := p.hosts["box"]
	bad.Token = "wrong"
	p.setHost("badtoken", bad)
	if _, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Host: "badtoken", Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}}); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Host: "box", Workspace: &runtime.SpawnWorkspace{Dir: filepath.Join(t.TempDir(), "none")}}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing dir: %v", err)
	}
	t.Setenv("ONLYBASH_REFUSE_REMOTE_SPAWN", "1")
	_, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Host: "box", Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err == nil || !strings.Contains(err.Error(), "refused the session") || !strings.Contains(err.Error(), "acceptRemoteSpawn") {
		t.Fatalf("B refusal: %v", err)
	}
	if mirrors := p.a.remote.mirrors(ctx, ""); len(mirrors) != 0 {
		t.Fatalf("mirrors after refusals: %d", len(mirrors))
	}
}

// 016 S13: a client attaches to B's session through A's proxy, and a
// permission prompt of B's session is answered from A.
func TestAttachRemoteThroughProxyAndForwardedApproval(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"touch approved.txt && rm -f approved.txt"}`}}},
		{Text: "ran it"},
	})
	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "asks", Host: "box", Notify: true, PermissionMode: "manual",
		Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	remoteID := strings.TrimPrefix(res.SessionID, "box:")
	deadline := time.Now().Add(5 * time.Second)
	for p.mirror(t, res.SessionID).Remote.Status != mirrorNeedsInput {
		if time.Now().After(deadline) {
			tk, _ := p.b.Store.GetTask(ctx, strings.TrimPrefix(res.TaskID, "box:"))
			t.Fatalf("mirror %+v; B task %s %q %s", p.mirror(t, res.SessionID).Remote, tk.State, tk.Error, tk.Execution.PermissionMode)
		}
		time.Sleep(20 * time.Millisecond)
	}

	get := func(path string, out any) int {
		req, _ := http.NewRequest("GET", p.aURL+"/v1/remote/hosts/box"+path, nil)
		req.Header.Set("Authorization", "Bearer "+secretTokenA)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
		return resp.StatusCode
	}
	var sess core.Session
	if code := get("/v1/sessions/"+remoteID, &sess); code != 200 || sess.ID != remoteID {
		t.Fatalf("proxied session: %d %+v", code, sess)
	}
	// Without A's own token the proxy is closed.
	resp, err := http.Get(p.aURL + "/v1/remote/hosts/box/v1/sessions/" + remoteID)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("proxy without A's token: %d", resp.StatusCode)
	}
	var approvals struct {
		Approvals []core.Approval `json:"approvals"`
	}
	task := strings.TrimPrefix(res.TaskID, "box:")
	if code := get("/v1/approvals?task_id="+task, &approvals); code != 200 || len(approvals.Approvals) == 0 {
		t.Fatalf("proxied approvals: %d %+v", code, approvals)
	}
	// The prompt is a question, as the TUI shows it: answer "Yes" from A.
	ap := approvals.Approvals[0]
	if len(ap.Questions) == 0 {
		t.Fatalf("approval without a question: %+v", ap)
	}
	answer, _ := json.Marshal(map[string]any{"answers": map[string]string{ap.Questions[0].Question: "Yes"}, "comment": "then tell me"})
	body := bytes.NewReader(answer)
	req, _ := http.NewRequest("POST", p.aURL+"/v1/remote/hosts/box/v1/approvals/"+ap.ID+"/answer", body)
	req.Header.Set("Authorization", "Bearer "+secretTokenA)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("decision through proxy: %d", resp.StatusCode)
	}
	notes := p.notices(t, 1)
	if !strings.Contains(notes[0], "ran it") {
		tk, _ := p.b.Store.GetTask(ctx, task)
		t.Fatalf("notice: %q; B task %s result %q calls %d", notes, tk.State, tk.Result, p.fakeB.Calls())
	}
	evs, _ := p.b.Store.ListEvents(ctx, task, 0, 0)
	if !slices.ContainsFunc(evs, func(ev *core.Event) bool { return ev.Type == "tool.end" && ev.Data["comment"] == "then tell me" }) {
		t.Fatal("the comment given on A did not reach the call on B")
	}
	// Deleting the mirror leaves B's session; on_host deletes it there.
	if err := p.a.remote.DeleteOnHost(ctx, res.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.b.Store.GetSession(ctx, remoteID); err == nil {
		t.Fatal("session still on B after DeleteOnHost")
	}
}

func TestRemoteHostsListHidesSecrets(t *testing.T) {
	p := newRemotePair(t, nil, nil)
	req, _ := http.NewRequest("GET", p.aURL+"/v1/remote/hosts", nil)
	req.Header.Set("Authorization", "Bearer "+secretTokenA)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), tokenB) {
		t.Fatalf("token in host list: %s", raw)
	}
	var out struct {
		Hosts []struct {
			Name, Status, MachineID, TokenSource string
		} `json:"hosts"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.Hosts) != 1 || !strings.Contains(string(raw), `"status":"ready"`) || !strings.Contains(string(raw), `"machine_id":"machine-b"`) || !strings.Contains(string(raw), `"token_source":"token"`) {
		t.Fatalf("hosts: %s", raw)
	}
}
