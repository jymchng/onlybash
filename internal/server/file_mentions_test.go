package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A mention brings its file only in the turn that a person's prompt starts on
// this computer, and not in the wake that follows it.
func TestMentionsComeFromThePerson(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "a.txt"), []byte("alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "<file path=\"a.txt\">\nalpha\n") {
				return say("seen")
			}
		}
		return say("nothing")
	})
	person := func() map[string]string {
		return map[string]string{InteractiveKey: "true", ProjectDirKey: project, core.MetaFileMentions: "a.txt"}
	}
	task := waitTask(t, w.srv, w.mustSubmit("", "explain @a.txt", person()))
	if task.Result != "seen" {
		t.Errorf("the person's prompt: %q (%s)", task.Result, task.Error)
	}
	unmarked := person()
	delete(unmarked, core.MetaFileMentions)
	if got := waitTask(t, w.srv, w.mustSubmit("", "explain @a.txt", unmarked)); got.Result != "nothing" {
		t.Errorf("a prompt nobody typed: %q", got.Result)
	}
	wake, err := wakeTask(task, core.WakeShell)
	if err != nil || wake.Metadata[core.MetaFileMentions] != "" {
		t.Errorf("the mark was copied: %v %v", wake, err)
	}

	for _, k := range notTyped {
		md := person()
		md[k] = "x"
		if got := w.srv.ext.fileMentions(&core.Task{Metadata: md}, nil, nil); got != nil {
			t.Errorf("%s: %v", k, got)
		}
	}
	if got := w.srv.ext.fileMentions(&core.Task{ParentTaskID: "tsk_1", Metadata: person()}, nil, nil); got != nil {
		t.Errorf("a subagent's task: %v", got)
	}
	if got := (&extensions{}).fileMentions(&core.Task{Metadata: person()}, nil, nil); got != nil {
		t.Errorf("a shared server: %v", got)
	}
	md := person()
	md[core.MetaFileMentions] = "writer\ngithub\na.txt"
	got := w.srv.ext.fileMentions(&core.Task{Metadata: md}, []agentdefs.Definition{{Name: "writer"}}, []runtime.ExternalTool{{Server: "github"}})
	if !slices.Equal(got, []string{"a.txt"}) {
		t.Errorf("an agent and a server keep their meaning: %v", got)
	}
}
