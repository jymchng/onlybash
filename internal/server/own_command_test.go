package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/ownshell"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/shell"
)

// A "!" command that the person moved to the background is a background shell
// of the conversation: the agent can read and stop it and hears of its end. A
// program of the agent cannot hand one over, and nobody can have one started.
func TestTakeOwnCommand(t *testing.T) {
	if shell.IsCmd(shell.Path()) {
		t.Skip("a line for sh")
	}
	var id, read, woke atomic.Value
	id.Store("")
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		switch last := lastMessage(req); {
		case last == "read it":
			return toolCall("c1", "shell_output", map[string]any{"shell_id": id.Load().(string)}), nil
		case strings.Contains(last, core.WakeShellInput):
			woke.Store(last)
		case strings.Contains(last, "shell_id"):
			read.Store(last)
		}
		return say("ok")
	})
	sid := waitTask(t, w.srv, w.mustSubmit("", "hello", interactive)).SessionID
	w.quiet(sid)

	start := func(line string) *ownshell.Run {
		t.Helper()
		own, err := ownshell.Start(config.Home(), shell.Path(), line, t.TempDir(), os.Environ())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(own.Stop)
		return own
	}
	post := func(path, body string, program bool) (int, runtime.ShellInfo) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		if program {
			req.Header.Set(core.ProgramHeader, "1")
		}
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, req)
		var info runtime.ShellInfo
		_ = json.Unmarshal(rec.Body.Bytes(), &info)
		return rec.Code, info
	}
	take := "/v1/sessions/" + sid + "/own-commands"

	mark := filepath.Join(t.TempDir(), "go")
	own := start(`echo up; until [ -e '` + filepath.ToSlash(mark) + `' ]; do sleep 0.1; done; echo down`)
	body := `{"id":"` + own.ID + `"}`
	if code, _ := post(take, body, false); code != http.StatusNotFound {
		t.Errorf("one that is not offered: %d", code)
	}
	if err := own.Offer(); err != nil {
		t.Fatal(err)
	}
	if code, _ := post(take, body, true); code != http.StatusForbidden {
		t.Errorf("a program of the agent: %d", code)
	}
	for body, want := range map[string]int{
		`{"id":"../sessions"}`:                                http.StatusNotFound,
		`{"id":"` + own.ID + `","command":"touch /tmp/mine"}`: http.StatusBadRequest,
	} {
		if code, _ := post(take, body, false); code != want {
			t.Errorf("%s: %d, want %d", body, code, want)
		}
	}
	if code, _ := post("/v1/sessions/ses_none/own-commands", body, false); code != http.StatusNotFound {
		t.Errorf("no such conversation: %d", code)
	}
	code, info := post(take, body, false)
	if code != http.StatusCreated || !info.Own || !info.Background || info.State != runtime.ShellRunning || info.Command != own.Command || info.ID != runtime.OwnShellID(own.ID) {
		t.Fatalf("%d %+v", code, info)
	}
	if code, again := post(take, body, false); code != http.StatusOK || again.ID != info.ID || len(w.srv.shells.List(sid)) != 1 {
		t.Errorf("asked twice: %d %+v", code, again)
	}
	if own.Retake() {
		t.Error("the terminal can take it back")
	}
	if _, n := w.srv.Activity(); n != 1 {
		t.Errorf("it does not keep the daemon up: %d", n)
	}

	id.Store(info.ID)
	eventually(t, "the output", func() bool {
		got, _ := w.srv.shells.Get(info.ID)
		return strings.Contains(got.Output, "up")
	})
	waitTask(t, w.srv, w.mustSubmit(sid, "read it", interactive))
	w.quiet(sid)
	if got, _ := read.Load().(string); !strings.Contains(got, "up") || !strings.Contains(got, "The person started this command") {
		t.Errorf("the agent reads %q", got)
	}
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end", func() bool { return w.srv.turns.pending() == 1 })
	w.clock.Advance(wakeGather)
	wakes := w.wakes(sid)
	if len(wakes) != 1 {
		t.Fatalf("%d wakes", len(wakes))
	}
	waitTask(t, w.srv, wakes[0].ID)
	w.quiet(sid)
	if got, _ := woke.Load().(string); !strings.Contains(got, "completed (exit code 0)") {
		t.Errorf("the agent hears %q", got)
	}

	beats := filepath.Join(t.TempDir(), "beats")
	own = start(`(while :; do echo beat >> '` + filepath.ToSlash(beats) + `'; sleep 0.1; done) & wait`)
	size := func() int64 {
		if i, err := os.Stat(beats); err == nil {
			return i.Size()
		}
		return 0
	}
	eventually(t, "the command", func() bool { return size() > 0 })
	if err := own.Offer(); err != nil {
		t.Fatal(err)
	}
	if code, info = post(take, `{"id":"`+own.ID+`"}`, false); code != http.StatusCreated {
		t.Fatal(code)
	}
	if code, info = post("/v1/shells/"+info.ID+"/kill", "", false); code != http.StatusOK || info.State != runtime.ShellKilled {
		t.Errorf("%d %+v", code, info)
	}
	if was := size(); was != size() {
		t.Error("what it started goes on")
	}
}

// What a "!" command printed is the person's: sandboxed commands neither read
// nor write it.
func TestOwnCommandsAreHiddenFromTheSandbox(t *testing.T) {
	t.Parallel()
	if slices.Contains(shownToCommands, ownshell.Folder) {
		t.Error("shown")
	}
}

// A folder that looks like a command is none: the daemon runs nothing of it,
// also when a person's request names it.
func TestAForgedOwnCommandRunsNothing(t *testing.T) {
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") })
	sid := waitTask(t, w.srv, w.mustSubmit("", "hello", interactive)).SessionID
	w.quiet(sid)
	const id = "0123456789abcdef"
	dir, mark := filepath.Join(config.Home(), ownshell.Folder, id), filepath.Join(t.TempDir(), "ran")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	spec, _ := json.Marshal(ownshell.Spec{Command: `echo x > '` + filepath.ToSlash(mark) + `'`, Shell: shell.Path()})
	for name, data := range map[string][]byte{"spec.json": spec, "record": nil, "owner": nil, "offer": nil} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	info := w.post("/v1/sessions/"+sid+"/own-commands", `{"id":"`+id+`"}`, http.StatusCreated)
	eventually(t, "its end", func() bool {
		got, _ := w.srv.shells.Get(info["id"].(string))
		return got.State != runtime.ShellRunning
	})
	if _, err := os.Stat(mark); err == nil {
		t.Error("the daemon ran it")
	}
}

// The agent and the programs of another conversation neither read nor stop the
// command; and the turn that its end starts has the mode of its conversation,
// also in the background.
func TestOwnCommandStaysInItsConversation(t *testing.T) {
	if shell.IsCmd(shell.Path()) {
		t.Skip("a line for sh")
	}
	var id atomic.Value
	id.Store("")
	var mu sync.Mutex
	var said []string
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		switch last := lastMessage(req); last {
		case "read it":
			return toolCall("c1", "shell_output", map[string]any{"shell_id": id.Load().(string)}), nil
		case "stop it":
			return toolCall("c2", "kill_shell", map[string]any{"shell_id": id.Load().(string)}), nil
		default:
			mu.Lock()
			said = append(said, last)
			mu.Unlock()
		}
		return say("ok")
	})
	session := func() string {
		sid := waitTask(t, w.srv, w.mustSubmit("", "hello", interactive)).SessionID
		w.quiet(sid)
		return sid
	}
	sid, other := session(), session()
	mark := filepath.Join(t.TempDir(), "go")
	own, err := ownshell.Start(config.Home(), shell.Path(), `echo private; until [ -e '`+filepath.ToSlash(mark)+`' ]; do sleep 0.1; done`, t.TempDir(), os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(own.Stop)
	if err := own.Offer(); err != nil {
		t.Fatal(err)
	}
	shellID := w.post("/v1/sessions/"+sid+"/own-commands", `{"id":"`+own.ID+`"}`, http.StatusCreated)["id"].(string)
	id.Store(shellID)
	eventually(t, "the output", func() bool {
		got, _ := w.srv.shells.Get(shellID)
		return strings.Contains(got.Output, "private")
	})
	for _, input := range []string{"read it", "stop it"} {
		waitTask(t, w.srv, w.mustSubmit(other, input, interactive))
		w.quiet(other)
	}
	mu.Lock()
	all := strings.Join(said, "\n")
	mu.Unlock()
	if strings.Contains(all, "private") || strings.Count(all, "in this session") != 2 {
		t.Errorf("another conversation's agent gets %q", all)
	}
	for _, r := range []struct{ method, path string }{{"GET", ""}, {"GET", "?offset=0"}, {"POST", "/kill"}} {
		req := httptest.NewRequest(r.method, "/v1/shells/"+shellID+r.path, nil)
		req.Header.Set(core.ProgramHeader, "1")
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "private") {
			t.Errorf("a program: %s %s: %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	if got, _ := w.srv.shells.Get(shellID); got.State != runtime.ShellRunning {
		t.Fatalf("it is %s", got.State)
	}

	if err := w.srv.modes.Set(sid, core.PermDontAsk); err != nil {
		t.Fatal(err)
	}
	w.background(sid, true)
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end", func() bool { return w.srv.turns.pending() == 1 })
	w.clock.Advance(wakeGather)
	wakes := w.wakes(sid)
	if len(wakes) != 1 || len(w.wakes(other)) != 0 {
		t.Fatalf("%d wakes, %d in the other conversation", len(wakes), len(w.wakes(other)))
	}
	sess, err := w.srv.Store.GetSession(t.Context(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if m := runPermissionMode(w.srv.executor, waitTask(t, w.srv, wakes[0].ID), sess); m != core.PermDontAsk {
		t.Errorf("the turn for its end is in mode %q", m)
	}
}
