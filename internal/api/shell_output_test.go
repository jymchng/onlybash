package api

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The output that a person leaves behind goes into its conversation: into the
// file, or to the turn that owns the file.
func TestKeepShellOutput(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	shells := runtime.NewShells()
	defer shells.Close()
	srv.SetShells(shells)
	h := srv.Handler()
	const path = "/v1/sessions/ses_a/shell-output"
	post := func(text string, want int) {
		t.Helper()
		if rec := doReq(t, h, "POST", path, map[string]any{"text": text}, nil); rec.Code != want {
			t.Fatalf("%q: %d %s, want %d", text, rec.Code, rec.Body, want)
		}
	}
	post("one", http.StatusNotFound)
	if err := mem.CreateSession(t.Context(), &core.Session{ID: "ses_a", AgentID: "agt_a"}); err != nil {
		t.Fatal(err)
	}
	post(" ", http.StatusBadRequest)
	post("one", http.StatusOK)
	post("two", http.StatusOK)

	task := &core.Task{ID: "tsk_a", AgentID: "agt_a", SessionID: "ses_a", State: core.TaskRunning, Input: "hi"}
	if err := mem.CreateTask(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	post("three", http.StatusConflict) // it starts, or it ends
	shells.OpenInbox("ses_a", "tsk_a")
	post("three", http.StatusAccepted)
	if got := shells.TakeUserMessages("ses_a", "tsk_a"); len(got) != 1 || got[0].Text != "three" || !got[0].NotTyped || !got[0].Shell || !got[0].Keep {
		t.Fatalf("the turn gets %+v", got)
	}

	// Card #483: what was posted to the turn before stays there when its client
	// goes, and is not there twice, also when the turn has read it.
	early := runtime.UserMessage{ID: "msg_early", Text: "four", NotTyped: true, Shell: true}
	if !shells.PostUserMessage("ses_a", early) {
		t.Fatal("the turn refused it")
	}
	keepEarly := func(want int) {
		t.Helper()
		if rec := doReq(t, h, "POST", path+"?id=msg_early", map[string]any{"text": "four"}, nil); rec.Code != want {
			t.Fatalf("%d %s, want %d", rec.Code, rec.Body, want)
		}
	}
	keepEarly(http.StatusAccepted)
	if got := shells.TakeUserMessages("ses_a", "tsk_a"); len(got) != 1 || !got[0].Keep {
		t.Fatalf("the turn gets %+v", got)
	}
	keepEarly(http.StatusAccepted)
	if got := shells.TakeUserMessages("ses_a", "tsk_a"); len(got) != 0 {
		t.Fatalf("the turn gets it again: %+v", got)
	}
	shells.DropInbox("ses_a", "tsk_a")
	keepEarly(http.StatusConflict)
	ended, err := mem.GetTask(t.Context(), "tsk_a")
	if err != nil {
		t.Fatal(err)
	}
	ended.State = core.TaskCancelled
	if err := mem.UpdateTask(t.Context(), ended, ended.Version); err != nil {
		t.Fatal(err)
	}
	keepEarly(http.StatusOK)
	keepEarly(http.StatusOK)

	dir, err := srv.transcriptDir("ses_a")
	if err != nil {
		t.Fatal(err)
	}
	tr := runtime.NewTranscript(filepath.Join(dir, "transcript.json"))
	if err := tr.Load(); err != nil {
		t.Fatal(err)
	}
	if got := tr.Entries(); len(got) != 3 || got[0].Content != "one" || got[1].Content != "two" || got[2].Content != "four" || got[0].Role != "user" {
		t.Fatalf("the conversation has %+v", got)
	}
}
