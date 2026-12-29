package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// blockFile makes every save of path fail, on any system and for root too: a
// folder with something in it is where the file belongs. unblock puts the
// file back.
func blockFile(t *testing.T, path string) (unblock func()) {
	t.Helper()
	check := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	check(os.Rename(path, path+".aside"))
	check(os.MkdirAll(filepath.Join(path, "x"), 0o700))
	return func() {
		check(os.Rename(path, path+".blocked"))
		// The autosave may have written the file by now: never over that.
		if err := os.Link(path+".aside", path); !errors.Is(err, os.ErrExist) {
			check(err)
		}
		check(os.RemoveAll(path + ".blocked"))
	}
}

// A conversation goes on while the disk takes nothing, is told once, and is
// whole on disk once there is room, without a restart.
func TestConversationOutlivesAFullDisk(t *testing.T) {
	var w *wakeHarness
	var seen string
	var during func()
	w = newHarnessWith(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		seen = ""
		for _, m := range req.Messages {
			seen += m.Content + "\n"
		}
		if during != nil {
			during()
		}
		return say("answer " + lastMessage(req))
	}, Options{StatePath: filepath.Join(t.TempDir(), "state.json")})
	data := w.srv.Config.DataDir
	sid := w.session(nil)
	saveNow(w.srv)
	path := filepath.Join(data, "sessions", sid, "memory", "transcript.json")

	turn := func(input string) *core.Task {
		t.Helper()
		k := waitTask(t, w.srv, w.mustSubmit(sid, input, nil))
		w.quiet(sid)
		if k.State != core.TaskCompleted || k.Result != "answer "+input {
			t.Fatalf("%s: %s %q %q", input, k.State, k.Result, k.Error)
		}
		return k
	}
	var unblock []func()
	// The disk fills in the middle of a turn.
	during = func() {
		during = nil
		for _, p := range []string{path, filepath.Join(data, "state.json"), filepath.Join(data, "sessions", sid, "events.jsonl")} {
			unblock = append(unblock, blockFile(t, p))
		}
	}
	two := turn("two")
	three := turn("three")
	if !strings.Contains(seen, "two\nanswer two\nthree") {
		t.Fatalf("the model was sent:\n%s", seen)
	}
	saveNow(w.srv)
	saveNow(w.srv)
	told := len(taskEvents(t, w.srv, two.ID, "storage.failed")) + len(taskEvents(t, w.srv, three.ID, "storage.failed"))
	if told != 1 {
		t.Errorf("told %d times, want once", told)
	}
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/sessions/"+sid+"/transcript?tail=1", nil))
	if !strings.Contains(rec.Body.String(), "answer three") {
		t.Errorf("the API shows %s", rec.Body)
	}
	if n, _ := w.srv.Activity(); n == 0 || w.srv.IdleFor() != 0 {
		t.Error("the daemon may exit with an unsaved conversation")
	}

	for _, f := range unblock {
		f()
	}
	saveNow(w.srv)
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "answer two") || !strings.Contains(string(b), "answer three") {
		t.Fatalf("%v, on disk:\n%s", err, b)
	}
	// On Windows a file that something reads just now is written at a later
	// try, as the daemon does it too.
	for end := time.Now().Add(20 * time.Second); w.srv.unsaved() && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		saveNow(w.srv)
	}
	if n, _ := w.srv.Activity(); n != 0 {
		reason, _ := w.srv.Unsaved()
		t.Errorf("%d still at work or unsaved: %q", n, reason)
	}
	b, _ = os.ReadFile(filepath.Join(data, "state.json"))
	if !strings.Contains(string(b), three.ID) {
		t.Error("the last task is not in the state file")
	}
	b, _ = os.ReadFile(filepath.Join(data, "sessions", sid, "events.jsonl"))
	for _, id := range []string{two.ID, three.ID} {
		if strings.Count(string(b), id+`"`) < 3 || !strings.Contains(string(b), "task.completed") {
			t.Errorf("events of %s are missing:\n%s", id, b)
		}
	}
}

// Two turns run at once in one conversation when the disk fills. Both are
// in the file once there is room.
func TestTwoTurnsAtOnceOutliveAFullDisk(t *testing.T) {
	started := make(chan struct{}, 2)
	free := map[string]chan struct{}{"first": make(chan struct{}), "second": make(chan struct{})}
	w := newHarnessWith(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		for name, ch := range free {
			if strings.Contains(lastMessage(req), name+" prompt") {
				started <- struct{}{}
				select {
				case <-ch:
					return say(name + " answer")
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
		}
		return say("ok")
	}, Options{StatePath: filepath.Join(t.TempDir(), "state.json")})
	sid := w.session(interactive)
	waitTask(t, w.srv, w.mustSubmit(sid, "zero prompt", interactive))
	w.quiet(sid)
	path := filepath.Join(w.srv.Config.DataDir, "sessions", sid, "memory", "transcript.json")
	ids := map[string]string{}
	for _, name := range []string{"first", "second"} {
		ids[name] = w.mustSubmit(sid, name+" prompt", interactive)
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the model was not asked", name)
		}
	}
	unblock := blockFile(t, path) // now, as a turn that starts reads the file
	for _, name := range []string{"second", "first"} {
		close(free[name])
		if k := waitTask(t, w.srv, ids[name]); k.State != core.TaskCompleted {
			t.Fatalf("%s: %s %s", name, k.State, k.Error)
		}
	}
	w.quiet(sid)
	unblock()
	saveNow(w.srv)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The turns are in the order of their prompts' times. A computer whose
	// clock was set back between the two gives the second the earlier one.
	var file struct {
		Entries []struct {
			Content   string
			Timestamp time.Time
		}
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	stamp := map[string]time.Time{}
	for _, e := range file.Entries {
		stamp[e.Content] = e.Timestamp
	}
	wants := []string{"zero prompt", "first prompt", "first answer", "second prompt", "second answer"}
	if stamp["second prompt"].Before(stamp["first prompt"]) {
		wants = []string{"zero prompt", "second prompt", "second answer", "first prompt", "first answer"}
	}
	at := -1
	for _, want := range wants {
		i := strings.Index(string(b), want)
		if i <= at || strings.Count(string(b), want) != 1 {
			t.Fatalf("%s missing, twice or out of order in:\n%s", want, b)
		}
		at = i
	}
}

// saveNow is one round of what happens every few seconds.
func saveNow(s *Server) {
	var err error
	if m, ok := s.Store.(interface{ Save() error }); ok {
		err = m.Save()
	}
	s.saveRound(err)
}

// What waits for a deleted session is not written again.
func TestDeletedSessionIsNotSavedLater(t *testing.T) {
	var during func()
	w := newHarnessWith(t, func(context.Context, model.Request) (*model.Response, error) {
		if during != nil {
			during()
		}
		return say("x")
	}, Options{})
	sid := w.session(nil)
	dir := filepath.Join(w.srv.Config.DataDir, "sessions", sid)
	during = func() { blockFile(t, filepath.Join(dir, "memory", "transcript.json")) }
	waitTask(t, w.srv, w.mustSubmit(sid, "two", nil))
	w.quiet(sid)
	if n := w.srv.transcripts.Len(); n != 1 {
		t.Fatalf("%d transcripts wait", n)
	}
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("DELETE", "/v1/sessions/"+sid, nil))
	saveNow(w.srv)
	if _, err := os.Stat(dir); !os.IsNotExist(err) || w.srv.transcripts.Len() != 0 {
		t.Fatalf("the session's folder is back (%v); DELETE said %d %s", err, rec.Code, rec.Body)
	}
}
