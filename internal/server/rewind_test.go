package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// rewindRig is a server whose scripted model runs shell commands in a
// project, apart from the machine's settings and git identity.
type rewindRig struct {
	t       *testing.T
	srv     *Server
	project string
	url     string
	n       int
}

func newRewindRig(t *testing.T, commands ...string) *rewindRig {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	var script []model.FakeTurn
	for i, c := range commands {
		if c == "FAIL" {
			script = append(script, model.FakeTurn{Err: fmt.Errorf("model broke")})
			continue
		}
		name, args := "bash", ""
		if list, ok := strings.CutPrefix(c, "TODO "); ok {
			name, args = "todo_write", `{"todos":[{"content":"`+list+`","status":"completed"}]}`
		} else {
			b, _ := json.Marshal(map[string]string{"command": c, "description": "run"})
			args = string(b)
		}
		script = append(script,
			model.FakeTurn{ToolCalls: []model.ToolCall{{ID: fmt.Sprint("c", i), Name: name, Arguments: args}}},
			model.FakeTurn{Text: "done"})
	}
	srv, _ := executorHarness(t, script)
	// A model takes longer to answer than the clocks of a virtual machine's
	// processors differ: what the turn wrote is older than its end.
	srv.Provider.(*model.Fake).AfterStream = func() { time.Sleep(100 * time.Millisecond) }
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &rewindRig{t: t, srv: srv, project: project}
	r.git("init", "-q")
	r.write("a.txt", "a\n")
	r.write("old.txt", "old\n")
	r.git("add", "-A")
	r.git("commit", "-qm", "init")
	now := core.Now()
	ex := core.DefaultExecutionConfig()
	ex.MaxRuntimeSec = 60
	ex.PermissionMode = core.PermBypass
	if err := srv.Store.CreateAgent(context.Background(), &core.Agent{ID: "agt_r", Name: "r", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: ex, Sandbox: core.SandboxConfig{Executor: "local"}, Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	r.url = ts.URL
	return r
}

func (r *rewindRig) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = r.project
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r *rewindRig) write(name, content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.project, name), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rewindRig) want(name, content string) {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.project, name))
	got := string(b)
	if os.IsNotExist(err) {
		got = "absent"
	}
	if got != content {
		r.t.Fatalf("%s = %q, want %q", name, got, content)
	}
}

// start submits a task; session "" opens a new one.
func (r *rewindRig) start(session, prompt string, meta map[string]string) string {
	r.t.Helper()
	r.n++
	md := map[string]string{ProjectDirKey: r.project}
	for k, v := range meta {
		md[k] = v
	}
	agent, err := r.srv.Store.GetAgent(context.Background(), "agt_r")
	if err != nil {
		r.t.Fatal(err)
	}
	task := &core.Task{ID: fmt.Sprintf("tsk_r%d", r.n), AgentID: "agt_r", SessionID: session, State: core.TaskAccepted,
		Input: prompt, Execution: agent.Execution, Metadata: md, CreatedAt: core.Now(), Version: 1}
	if err := r.srv.Store.CreateTask(context.Background(), task); err != nil {
		r.t.Fatal(err)
	}
	if err := r.srv.executor.Run(context.Background(), task.ID); err != nil {
		r.t.Fatal(err)
	}
	return task.ID
}

func (r *rewindRig) turn(session, prompt string) *core.Task {
	r.t.Helper()
	return waitTask(r.t, r.srv, r.start(session, prompt, nil))
}

func (r *rewindRig) call(method, session string, body any) (int, map[string]any) {
	r.t.Helper()
	var in io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		in = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, r.url+"/v1/sessions/"+session+"/rewind", in)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, out
}

func (r *rewindRig) records(session string) []*snapshot.Record {
	r.t.Helper()
	recs, _, err := r.srv.snapshots.Records(session)
	if err != nil {
		r.t.Fatal(err)
	}
	return recs
}

func (r *rewindRig) prompts(session string) []map[string]any {
	r.t.Helper()
	code, out := r.call("GET", session, nil)
	if code != 200 {
		r.t.Fatalf("GET: %d %v", code, out)
	}
	var ps []map[string]any
	for _, p := range out["prompts"].([]any) {
		ps = append(ps, p.(map[string]any))
	}
	return ps
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

// The acceptance case: a turn that edits, creates and deletes files through
// bash is undone by "both", and undo brings the edits back.
func TestRewindBothAndUndo(t *testing.T) {
	r := newRewindRig(t, "echo first > first.txt", "echo agent > a.txt; echo new > new.txt; rm old.txt")
	ses := r.turn("", "one").SessionID
	second := r.turn(ses, "two")
	r.want("a.txt", "agent\n")
	ps := r.prompts(ses)
	if len(ps) != 2 || ps[1]["task_id"] != second.ID || ps[1]["files"] != 3.0 || ps[1]["insertions"] != 2.0 || ps[1]["deletions"] != 2.0 || ps[1]["can_restore_files"] != true {
		t.Fatalf("prompts %v", ps)
	}
	code, out := r.call("POST", ses, map[string]any{"task_id": second.ID, "scope": "both", "dry_run": true})
	if code != 200 || out["conversation"] != "cut" || len(r.prompts(ses)) != 2 {
		t.Fatalf("dry run %d %v", code, out)
	}
	r.want("a.txt", "agent\n")
	if code, out = r.call("POST", ses, map[string]any{"task_id": second.ID, "scope": "both"}); code != 200 || out["conversation"] != "cut" {
		t.Fatalf("%d %v", code, out)
	}
	r.want("a.txt", "a\n")
	r.want("new.txt", "absent")
	r.want("old.txt", "old\n")
	r.want("first.txt", "first\n")
	if ps := r.prompts(ses); len(ps) != 1 {
		t.Fatalf("prompts %v", ps)
	}
	if code, out = r.call("POST", ses, map[string]any{"undo": true}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	r.want("a.txt", "agent\n")
	r.want("new.txt", "new\n")
	r.want("old.txt", "absent")

	// Before the first prompt nothing is left to cut: a new session is due.
	first := ps[0]["task_id"]
	if code, out = r.call("POST", ses, map[string]any{"task_id": first, "scope": "both"}); code != 200 || out["conversation"] != "new_session" {
		t.Fatalf("%d %v", code, out)
	}
	r.want("first.txt", "absent")
	r.want("a.txt", "a\n")
}

// Card #447: after a rewind the todo list still said that the undone work was
// completed, and the model reported it as done.
func TestRewindTodos(t *testing.T) {
	r := newRewindRig(t, "TODO first", "echo x > x.txt", "TODO rename", "echo y > y.txt", "TODO again")
	ses := r.turn("", "one").SessionID
	second, third := r.turn(ses, "two").ID, r.turn(ses, "three").ID
	root, err := r.srv.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(root, "sessions", ses, "memory", "todo.json")
	want := func(text string) {
		t.Helper()
		if b, _ := os.ReadFile(list); !strings.Contains(string(b), text) {
			t.Fatalf("the list is %s, want %q", b, text)
		}
	}
	want("rename")
	for _, task := range []string{third, second} { // the second turn wrote no list
		if code, out := r.call("POST", ses, map[string]any{"task_id": task, "scope": "conversation"}); code != 200 || out["conversation"] != "cut" {
			t.Fatalf("%d %v", code, out)
		}
		want("first")
	}
	// What the list was before a summary is not known.
	r.turn(ses, "two again")
	fourth := r.turn(ses, "three again").ID
	tr, err := (&rewinder{r.srv}).transcript(ses)
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.Replace(slices.DeleteFunc(tr.Entries(), func(e runtime.TranscriptEntry) bool {
		return e.TaskID != fourth && len(e.ToolCalls) > 0 && strings.Contains(e.ToolCalls[0].Arguments, "first")
	})); err != nil {
		t.Fatal(err)
	}
	if code, out := r.call("POST", ses, map[string]any{"task_id": fourth, "scope": "conversation"}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	want("null")
}

// S59-11: with a conflict, "both" leaves the transcript and the files.
func TestRewindConflictCutsNothing(t *testing.T) {
	r := newRewindRig(t, "true", "echo agent > a.txt; echo agent > old.txt")
	ses := r.turn("", "one").SessionID
	second := r.turn(ses, "two")
	r.write("a.txt", "person\n")
	body := map[string]any{"task_id": second.ID, "scope": "both"}
	code, out := r.call("POST", ses, body)
	if code != 409 || errCode(out) != "rewind_conflict" || !strings.Contains(fmt.Sprint(out), "a.txt") {
		t.Fatalf("%d %v", code, out)
	}
	r.want("a.txt", "person\n")
	r.want("old.txt", "agent\n")
	if len(r.prompts(ses)) != 2 {
		t.Fatal("the transcript was cut")
	}
	body["on_conflict"] = "skip"
	if code, out = r.call("POST", ses, body); code != 200 || out["conversation"] != "cut" {
		t.Fatalf("%d %v", code, out)
	}
	r.want("a.txt", "person\n")
	r.want("old.txt", "old\n")
}

func TestRewindRequestsAreChecked(t *testing.T) {
	r := newRewindRig(t, "true")
	ses := r.turn("", "one").SessionID
	for _, b := range []map[string]any{
		{}, {"task_id": "tsk_r1"}, {"task_id": "tsk_r1", "scope": "all"}, {"scope": "files"},
		{"task_id": "tsk_r1", "scope": "files", "on_conflict": "maybe"}, {"undo": true, "scope": "both"}, {"undo": true, "task_id": "tsk_r1"},
	} {
		if code, out := r.call("POST", ses, b); code != 400 {
			t.Errorf("%v: %d %v", b, code, out)
		}
	}
	if code, out := r.call("POST", ses, map[string]any{"undo": true}); code != 409 || errCode(out) != "files_unavailable" {
		t.Errorf("undo of nothing: %d %v", code, out)
	}
	if code, _ := r.call("POST", ses, map[string]any{"task_id": "tsk_none", "scope": "both"}); code != 404 {
		t.Errorf("unknown prompt: %d", code)
	}
	if code, _ := r.call("GET", "ses_none", nil); code != 404 {
		t.Errorf("unknown session: %d", code)
	}
}

// S59-9: completed, failed and cancelled turns have a before and an after,
// written before the task ends; a subagent's run has none.
func TestSnapshotForEveryOutcome(t *testing.T) {
	r := newRewindRig(t, "echo 1 > a.txt", "FAIL", "echo 3 > a.txt; sleep 30")
	done := r.turn("", "one")
	ses := done.SessionID
	failed := r.turn(ses, "two")
	id := r.start(ses, "three", nil)
	deadline := time.Now().Add(15 * time.Second)
	for {
		if b, _ := os.ReadFile(filepath.Join(r.project, "a.txt")); string(b) == "3\n" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the command never ran")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, out := r.call("POST", ses, map[string]any{"task_id": done.ID, "scope": "files"}); code != 409 || errCode(out) != "session_busy" {
		t.Fatalf("restore under a turn: %d %v", code, out)
	}
	r.srv.executor.Cancel(id)
	cancelled := waitTask(t, r.srv, id)
	if done.State != core.TaskCompleted || failed.State != core.TaskFailed || cancelled.State != core.TaskCancelled {
		t.Fatalf("states %s %s %s", done.State, failed.State, cancelled.State)
	}
	recs := r.records(ses)
	if len(recs) != 3 {
		t.Fatalf("%d records", len(recs))
	}
	for i, rec := range recs {
		if rec.Before == "" || rec.After == "" || rec.Error != "" {
			t.Errorf("record %d: %+v", i, rec)
		}
	}
	if recs[2].Files != 1 {
		t.Errorf("the cancelled turn's change is missing: %+v", recs[2])
	}

	task := &core.Task{ID: "tsk_sub", Metadata: map[string]string{ProjectDirKey: r.project}}
	sub := &core.Session{ID: "ses_sub"}
	turn := r.srv.executor.beginSnapshot(context.Background(), task, sub, 1)
	if turn == nil {
		t.Fatal("a subagent's run does not count as activity")
	}
	if code, out := r.call("POST", ses, map[string]any{"task_id": done.ID, "scope": "files"}); code != 409 || errCode(out) != "project_busy" {
		t.Fatalf("restore under a subagent: %d %v", code, out)
	}
	r.srv.snapshots.End(context.Background(), turn)
	if recs := r.records("ses_sub"); len(recs) != 0 {
		t.Fatalf("a subagent has snapshots: %+v", recs)
	}
}

// S59-10: two sessions in one project mark each other.
func TestSharedProject(t *testing.T) {
	r := newRewindRig(t, "touch one; while [ ! -e two ]; do sleep 0.05; done", "true")
	// The scripted model answers in call order, so the second session only
	// starts once the first runs its command.
	a := r.start("", "one", nil)
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(r.project, "one")); err == nil {
			break
		}
		if i > 600 {
			t.Fatal("the first turn never ran")
		}
		time.Sleep(25 * time.Millisecond)
	}
	b := waitTask(t, r.srv, r.start("", "two", nil))
	if code, out := r.call("POST", b.SessionID, map[string]any{"task_id": b.ID, "scope": "files"}); code != 409 || errCode(out) != "project_busy" {
		t.Fatalf("%d %v", code, out)
	}
	r.write("two", "")
	first := waitTask(t, r.srv, a)
	if got := r.records(first.SessionID)[0].SharedWith; len(got) != 1 || got[0] != b.SessionID {
		t.Fatalf("first shared with %v", got)
	}
	if got := r.records(b.SessionID)[0].SharedWith; len(got) != 1 || got[0] != first.SessionID {
		t.Fatalf("second shared with %v", got)
	}
}

// S59-11: deleting a session drops its snapshots.
func TestDeleteSessionDropsSnapshots(t *testing.T) {
	r := newRewindRig(t, "echo x > a.txt")
	ses := r.turn("", "one").SessionID
	stores := filepath.Join(r.srv.Config.DataDir, "snapshots")
	if left, _ := os.ReadDir(stores); len(left) != 1 {
		t.Fatalf("stores %v", left)
	}
	req, _ := http.NewRequest("DELETE", r.url+"/v1/sessions/"+ses, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 204 {
		t.Fatal(resp, err)
	}
	resp.Body.Close()
	if left, _ := os.ReadDir(stores); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

// Off: no snapshot process, nothing on disk, and the reason is given.
func TestFileSnapshotsOff(t *testing.T) {
	for name, off := range map[string]func(t *testing.T, r *rewindRig){
		"user": func(t *testing.T, r *rewindRig) { writeSettings(t, config.Home(), `{"fileSnapshots": false}`) },
		"project": func(t *testing.T, r *rewindRig) {
			writeSettings(t, filepath.Join(r.project, ".onlybash"), `{"fileSnapshots": false}`)
		},
		"claude": func(t *testing.T, r *rewindRig) {
			writeSettings(t, config.Home(), `{"fileCheckpointingEnabled": false}`)
		},
		"env": func(t *testing.T, r *rewindRig) { t.Setenv("ONLYBASH_DISABLE_FILE_CHECKPOINTING", "1") },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRewindRig(t, "echo x > a.txt")
			off(t, r)
			task := r.turn("", "one")
			if left, err := os.ReadDir(filepath.Join(r.srv.Config.DataDir, "snapshots")); err == nil {
				t.Fatalf("snapshots/ exists: %v", left)
			}
			if fileExists(filepath.Join(r.srv.Config.DataDir, "sessions", task.SessionID, "snapshots.json")) {
				t.Fatal("a record was written")
			}
			_, out := r.call("GET", task.SessionID, nil)
			if !strings.Contains(fmt.Sprint(out["files_off"]), "turned off") {
				t.Fatalf("%v", out)
			}
			if code, out := r.call("POST", task.SessionID, map[string]any{"task_id": task.ID, "scope": "files"}); code != 409 || errCode(out) != "files_unavailable" {
				t.Fatalf("%d %v", code, out)
			}
		})
	}
}

func writeSettings(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A message sent while the snapshot before a turn is being taken joins that
// turn: with git held up, the session says a turn is running.
func TestMessageDuringSnapshot(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the slow git is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	reached, gate := filepath.Join(bin, "reached"), filepath.Join(bin, "gate")
	slow := filepath.Join(bin, "slow")
	script := fmt.Sprintf("#!/bin/sh\nif [ -e '%s' ]; then : > '%s'; while [ ! -e '%s' ]; do sleep 0.01; done; fi\nexec '%s' \"$@\"\n", slow, reached, gate, real)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r := newRewindRig(t, "true", "true")
	ses := r.turn("", "one").SessionID
	if err := os.WriteFile(slow, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	id := r.start(ses, "two", nil)
	eventually(t, "the snapshot", func() bool { _, err := os.Stat(reached); return err == nil })
	joined := false
	for end := time.Now().Add(2 * time.Second); !joined && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		joined = r.srv.shells.PostUserMessage(ses, runtime.UserMessage{ID: "m1", Text: "also this"})
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitTask(t, r.srv, id)
	if !joined {
		t.Fatal("no turn was running while the snapshot was taken")
	}
	if r.srv.shells.PostUserMessage(ses, runtime.UserMessage{Text: "late"}) {
		t.Fatal("an ended turn takes messages")
	}
}

// A snapshot that fails never stops a turn, and is reported once.
func TestFailedSnapshotLeavesTheTurnAlone(t *testing.T) {
	r := newRewindRig(t, "true", "true")
	data, err := r.srv.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "snapshots"), nil, 0o600); err != nil { // no store can be made
		t.Fatal(err)
	}
	first := r.turn("", "a")
	second := r.turn(first.SessionID, "b")
	if first.State != core.TaskCompleted || second.State != core.TaskCompleted {
		t.Fatalf("%s %s", first.State, second.State)
	}
	evs := taskEvents(t, r.srv, first.ID, "snapshot.failed")
	if len(evs) != 1 || evs[0].Data["reason"] == "" || len(taskEvents(t, r.srv, second.ID, "snapshot.failed")) != 0 {
		t.Fatalf("events %+v", evs)
	}
}

// A turn that waits for its snapshot says so, and only then.
func TestSlowSnapshotSaysSo(t *testing.T) {
	r := newRewindRig(t, "true")
	task := r.turn("", "a")
	sess, err := r.srv.Store.GetSession(context.Background(), task.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	e := r.srv.executor
	turn := r.srv.snapshots.Join(context.Background(), sess.ID, "tsk_slow", r.project, true)
	defer r.srv.snapshots.End(context.Background(), turn)
	e.sayWhenSlow(context.Background(), task, sess, turn, time.Hour)()
	stop := e.sayWhenSlow(context.Background(), task, sess, turn, 0)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		e.flushEvents(task.ID)
		if len(taskEvents(t, r.srv, task.ID, "snapshot.waiting")) > 0 || time.Now().After(deadline) {
			break
		}
	}
	stop()
	if evs := taskEvents(t, r.srv, task.ID, "snapshot.waiting"); len(evs) != 1 || evs[0].Data["when"] != "before" {
		t.Fatalf("events %+v", evs)
	}
}

// GET /diff: what a command changed counts, for a turn and for the session.
func TestSessionDiff(t *testing.T) {
	r := newRewindRig(t, "echo two > a.txt", "echo new > new.txt")
	first := r.turn("", "one")
	second := r.turn(first.SessionID, "two")
	get := func(task string) map[string]any {
		t.Helper()
		resp, err := http.Get(r.url + "/v1/sessions/" + first.SessionID + "/diff?task_id=" + task)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%d, %v, %v", resp.StatusCode, out, err)
		}
		return out
	}
	patch := func(task string) string { s, _ := get(task)["patch"].(string); return s }
	if p := patch(second.ID); !strings.Contains(p, "+new") || strings.Contains(p, "a.txt") {
		t.Errorf("the second turn: %s", p)
	}
	if p := patch(""); !strings.Contains(p, "+new") || !strings.Contains(p, "+two") {
		t.Errorf("the session: %s", p)
	}
	if why, _ := get("tsk_none")["reason"].(string); why == "" {
		t.Error("an unknown turn has no reason")
	}
}
