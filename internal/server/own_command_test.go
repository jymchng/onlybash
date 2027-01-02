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
