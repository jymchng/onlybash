package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #487: /subtask directly after /branch or --fork-session. The copy has
// no turn yet; the subagent gets what the original's last one was sent with,
// and reports to the copy.
func TestSubtaskInANewBranch(t *testing.T) {
	var mu sync.Mutex
	var told []string
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, lastMessage(req))
		if strings.HasSuffix(lastMessage(req), "count the tests") {
			if len(req.Messages) < 3 {
				t.Errorf("without the conversation: %+v", req.Messages)
			}
			return say("There are 12.")
		}
		return say("ok")
	})
	ctx := context.Background()
	flags := map[string]string{InteractiveKey: "true", "append_system_prompt": "Be brief.", "disallowed_tools": "web_search", "add_dirs": t.TempDir()}
	from := w.session(flags)
	if err := w.srv.modes.Set(from, core.PermAcceptEdits); err != nil {
		t.Fatal(err)
	}
	branch := func(of string) string {
		now := core.Now()
		s := &core.Session{ID: core.NewID(core.PrefixSession), AgentID: w.agent.ID, Runtime: core.RuntimeFreehand, Version: 1, CreatedAt: now, UpdatedAt: now}
		if err := w.srv.Store.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("PATCH", "/v1/sessions/"+s.ID, strings.NewReader(`{"copy_of":"`+of+`"}`)))
		if rec.Code != http.StatusOK {
			t.Fatal(rec.Body.String())
		}
		src, err := w.srv.executor.workspace(&core.Session{ID: from})
		if err != nil {
			t.Fatal(err)
		}
		dst, err := w.srv.executor.workspace(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := runtime.ForkTranscript(w.srv.transcripts, src, dst); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	first := branch(from)
	sid := branch(first) // a branch of a branch, neither with a turn
	code, id := w.subtask(sid, "count the tests")
	if code != http.StatusAccepted {
		t.Fatal(code)
	}
	child := waitTask(t, w.srv, id)
	if child.State != core.TaskCompleted || child.Metadata[forkKey] != sid || child.Execution.PermissionMode != core.PermAcceptEdits {
		t.Errorf("child %+v", child)
	}
	for k, v := range flags {
		if k != InteractiveKey && child.Metadata[k] != v {
			t.Errorf("%s = %q", k, child.Metadata[k])
		}
	}
	if p, err := w.srv.Store.GetTask(ctx, child.ParentTaskID); err != nil || p.SessionID != sid {
		t.Errorf("its parent is not the branch's: %+v, %v", p, err)
	}
	var wakes []*core.Task
	for end := time.Now().Add(10 * time.Second); len(wakes) == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		w.clock.Advance(wakeGather)
		wakes = w.wakes(sid)
	}
	if len(wakes) != 1 {
		t.Fatalf("%d wakes in the branch", len(wakes))
	}
	waitTask(t, w.srv, wakes[0].ID)
	if n := len(w.tasks(from)) + len(w.tasks(first)); n != 1 {
		t.Errorf("%d turns before the branch, want 1", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if last := told[len(told)-1]; !strings.Contains(last, "There are 12.") {
		t.Errorf("told %q", last)
	}
}

// What is meant for a copy in the background is not for a branch.
func TestABranchIsNoBackgroundCopy(t *testing.T) {
	h := treeHarness(t, toolCalls("bash echo x > b.txt"))
	from := &core.Session{ID: "ses_branch", CopyOf: "ses_x", Branched: true}
	task := &core.Task{Metadata: map[string]string{ProjectDirKey: h.project}}
	if text := h.srv.executor.ownTree(context.Background(), task, from); text != "" {
		t.Errorf("it is told: %s", text)
	}
	from.Branched = false
	if text := h.srv.executor.ownTree(context.Background(), task, from); text == "" {
		t.Error("a copy made with /fork is told nothing")
	}
}
