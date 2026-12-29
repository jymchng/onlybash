//go:build unix

package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// rebuildHome is the folder of a daemon that had three conversations with a turn
// each, the second one archived, in the bypass mode and with a name, and a schedule.
func rebuildHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	srv := crashServer(t, dir, answers(3), nil)
	ctx, now := context.Background(), core.Now()
	crashSeed(t, srv)
	for i, id := range []string{"ses_one", "ses_two", "ses_three"} {
		x := &core.Session{ID: id, AgentID: "agt_test", Runtime: core.RuntimeFreehand, Model: "fake-1", Provider: "fake",
			Status: core.SessionStopped, Version: 1, CreatedAt: now, UpdatedAt: now}
		if i == 1 {
			x.Title, x.Archived, x.PermissionMode, x.PermissionModeAt = "My name", true, core.PermBypass, now
		}
		mustDo(t, srv.Store.CreateSession(ctx, x))
		task := &core.Task{ID: "tsk_" + id[4:], AgentID: "agt_test", SessionID: id, State: core.TaskAccepted, Input: "prompt of " + id,
			Execution: core.DefaultExecutionConfig(), Metadata: map[string]string{ProjectDirKey: "/work/" + id}, CreatedAt: core.Now(), Version: 1}
		mustDo(t, srv.Store.CreateTask(ctx, task))
		mustDo(t, srv.executor.Run(ctx, task.ID))
		if got := waitTask(t, srv, task.ID); got.State != core.TaskCompleted {
			t.Fatal(got.State, got.Error)
		}
	}
	next := now.Add(time.Hour)
	mustDo(t, srv.Store.CreateSchedule(ctx, &core.Schedule{ID: "sch_1", Name: "s", Prompt: "p", Daily: "09:00", ProjectDir: "/work", Status: core.ScheduleActive,
		NextAt: &next, PermissionMode: core.PermBypass, Version: 1, CreatedAt: now, UpdatedAt: now}))
	mustDo(t, srv.Close())
	return dir
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Card #493: whatever is left of a damaged list of conversations, the next daemon
// starts with all of them, keeps the damaged file, and does nothing by itself.
func TestADamagedListIsRebuilt(t *testing.T) {
	half := func(b []byte) []byte { return b[:len(b)/2] }
	for name, c := range map[string]struct {
		damage   func([]byte) []byte
		noCopy   bool // no last good copy either
		schedule bool
		named    bool
	}{
		"cut in half":                {half, false, true, true},
		"empty":                      {func([]byte) []byte { return nil }, false, true, true},
		"zeros":                      {func(b []byte) []byte { return make([]byte, len(b)) }, false, true, true},
		"a hole":                     {hole, true, true, true},
		"the last bracket":           {func(b []byte) []byte { return b[:len(b)-1] }, true, true, true},
		"empty, only the folders":    {func([]byte) []byte { return nil }, true, false, false},
		"no JSON, only the folders":  {func([]byte) []byte { return []byte("<html>") }, true, false, false},
		"cut in half, without copy":  {half, true, false, true},
		"another format, the copy":   {func([]byte) []byte { return []byte(`{"version":0}`) }, false, true, true},
		"another thing, the folders": {func([]byte) []byte { return []byte(`[1]`) }, true, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := rebuildHome(t)
			path := filepath.Join(dir, "state.json")
			b, err := os.ReadFile(path)
			mustDo(t, err)
			bad := c.damage(b)
			mustDo(t, os.Remove(path)) // the last good copy is the same file
			mustDo(t, os.WriteFile(path, bad, 0o600))
			if c.noCopy {
				mustDo(t, os.Remove(path+".last"))
			}
			p := answers(1)
			srv := crashServer(t, dir, p, nil)
			ctx := context.Background()
			rows, err := srv.Store.ListTasks(ctx, store.TaskFilter{Resumable: true, LatestPerSession: true})
			mustDo(t, err)
			got := map[string]string{}
			for _, r := range rows {
				got[r.SessionID] = r.Input + " in " + r.Metadata[ProjectDirKey] + ", " + string(r.State)
			}
			for _, id := range []string{"ses_one", "ses_two", "ses_three"} {
				if want := "prompt of " + id + " in /work/" + id + ", COMPLETED"; got[id] != want {
					t.Errorf("%s: %q, want %q", id, got[id], want)
				}
				x, err := srv.Store.GetSession(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if x.Model != "fake-1" || x.Provider != "fake" || x.PermissionMode != core.PermManual {
					t.Errorf("%s: %s %s %q", id, x.Provider, x.Model, x.PermissionMode)
				}
				if id == "ses_two" && c.named && (x.Title != "My name" || !x.Archived) {
					t.Errorf("name %q, archived %v", x.Title, x.Archived)
				}
			}
			list, err := srv.Store.ListSchedules(ctx)
			mustDo(t, err)
			if c.schedule != (len(list) == 1) {
				t.Errorf("schedules %v", list)
			}
			for _, s := range list {
				if s.Status != core.SchedulePaused || s.NextAt != nil || !strings.Contains(s.StatusReason, "rebuilt") {
					t.Errorf("schedule %+v", s)
				}
			}
			r := store.ReadRebuilt(dir)
			if r == nil {
				t.Fatal("nothing is said")
			}
			if kept, err := os.ReadFile(r.Kept); err != nil || string(kept) != string(bad) {
				t.Errorf("the damaged file is not kept: %v", err)
			}
			if r.Conversations != 3 || r.Nowhere != 0 || !strings.Contains(r.String(), "3 conversations are in it") || r.NoSchedules == c.schedule {
				t.Errorf("%+v\n%s", r, r)
			}
			// A conversation goes on where it was.
			mustDo(t, srv.Store.CreateTask(ctx, &core.Task{ID: "tsk_more", AgentID: rows[0].AgentID, SessionID: "ses_one", State: core.TaskAccepted, Input: "more",
				Execution: core.DefaultExecutionConfig(), CreatedAt: core.Now(), Version: 1}))
			mustDo(t, srv.executor.Run(ctx, "tsk_more"))
			waitTask(t, srv, "tsk_more")
			if req := p.Requests()[0]; !strings.Contains(fmt.Sprint(req.Messages), "prompt of ses_one") {
				t.Errorf("the model does not get the conversation: %v", req.Messages)
			}
			mustDo(t, srv.Close())
			if m, err := store.OpenMemoryFile(path); m == nil || err != nil {
				t.Errorf("the next start: %v", err)
			}
		})
	}
}

// hole breaks one record in the middle.
func hole(b []byte) []byte {
	b = append([]byte{}, b...)
	i := strings.Index(string(b), `"task_id":"tsk_two"`)
	copy(b[i:], make([]byte, 30))
	return b
}

// A subagent's session does not come back as a conversation of its own.
func TestRebuiltSubagentsStayBelow(t *testing.T) {
	dir := t.TempDir()
	log := func(id, lines string) {
		mustDo(t, os.MkdirAll(filepath.Join(dir, "sessions", id), 0o700))
		mustDo(t, os.WriteFile(filepath.Join(dir, "sessions", id, "events.jsonl"), []byte(lines), 0o600))
	}
	const at = `"at":"2026-12-28T12:00:00Z"`
	log("ses_main", `{"event_id":"e1","task_id":"tsk_m","session_id":"ses_main","seq":1,"type":"task.started","data":{"mode":"autonomous"},`+at+`}
{"event_id":"e2","task_id":"tsk_m","session_id":"ses_main","seq":2,"type":"subagent.started","data":{"child_task_id":"tsk_kid"},`+at+`}
`)
	log("ses_kid", `{"event_id":"e3","task_id":"tsk_kid","session_id":"ses_kid","seq":1,"type":"task.started","data":{"mode":"autonomous"},`+at+`}
`)
	mustDo(t, os.WriteFile(filepath.Join(dir, "state.json"), nil, 0o600))
	srv := crashServer(t, dir, answers(0), nil)
	kid, err := srv.Store.GetTask(t.Context(), "tsk_kid")
	mustDo(t, err)
	if r := store.ReadRebuilt(dir); kid.ParentTaskID != "tsk_m" || r.Conversations != 1 || r.Folders != 1 || r.Nowhere != 1 {
		t.Errorf("parent %q, %+v", kid.ParentTaskID, r)
	}
}

// A daemon killed while it deletes a conversation leaves neither its folder nor a
// record of it, also when the list is damaged as well.
func TestAHalfDeletedConversationGoes(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		dir := rebuildHome(t)
		sessions := filepath.Join(dir, "sessions")
		mustDo(t, os.Rename(filepath.Join(sessions, "ses_two"), filepath.Join(sessions, ".deleted-ses_two")))
		if damaged {
			path := filepath.Join(dir, "state.json")
			b, err := os.ReadFile(path)
			mustDo(t, err)
			mustDo(t, os.Remove(path))
			mustDo(t, os.WriteFile(path, b[:len(b)-1], 0o600))
		}
		srv := crashServer(t, dir, answers(0), nil)
		if _, err := srv.Store.GetSession(t.Context(), "ses_two"); err == nil {
			t.Errorf("damaged %v: the conversation is in the list", damaged)
		}
		if _, err := srv.Store.GetSession(t.Context(), "ses_one"); err != nil {
			t.Error(err)
		}
		left, _ := filepath.Glob(filepath.Join(sessions, ".deleted-*"))
		if len(left) != 0 {
			t.Errorf("damaged %v: %v", damaged, left)
		}
		if r := store.ReadRebuilt(dir); damaged && r.Conversations != 2 {
			t.Errorf("%+v", r)
		}
	}
}
