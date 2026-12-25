//go:build unix

package server

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #410: a daemon that restarts in the middle of a conversation, stopped or
// killed, goes on with the hooks of its skills, and a once hook that ran does
// not run again. A copy of the conversation has them too, and the end of the
// conversation takes them away for good.
func TestSkillHooksOutliveARestart(t *testing.T) {
	h := newHookHarness(t, nil)
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	start := func(dir string) {
		h.srv = crashServer(t, dir, model.NewFake(repeatTurns(4, "true")), func(o *Options) { o.LocalProjects = true })
	}
	restart := func() {
		_ = h.srv.Close()
		start(dir)
	}
	want := func(session, input, hooks string) {
		t.Helper()
		h.turn(session, input, nil)
		data, _ := os.ReadFile(log)
		_ = os.Remove(log)
		if got := strings.Join(strings.Fields(string(data)), " "); got != hooks {
			t.Fatalf("%s: %q, want %q", input, got, hooks)
		}
	}
	h.write(filepath.Join(os.Getenv("HOME"), ".claude", "skills", "guard", "SKILL.md"), "---\nname: guard\ndescription: d\nhooks:\n"+
		fileHook("PreToolUse", "echo pre >> '"+log+"'", "")+
		fileHook("PostToolUse", "echo once >> '"+log+"'", "          once: true\n")+"---\nBe careful.\n")
	decide(t, h.project, "guard")
	start(dir)
	ctx := context.Background()
	if err := h.srv.Store.CreateAgent(ctx, &core.Agent{ID: "agt_spawner", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: core.Now(), UpdatedAt: core.Now()}); err != nil {
		t.Fatal(err)
	}
	crashSeed(t, h.srv)

	h.turn(crashSession, "/guard", nil)
	state, err := os.ReadFile(filepath.Join(dir, "state.json")) // no Close: what a kill leaves
	if err != nil || !strings.Contains(string(state), "skill_hooks") {
		t.Fatalf("not on disk: %v", err)
	}
	_ = os.Remove(log)
	restart()
	want(crashSession, "after a restart", "pre")

	web := httptest.NewServer(h.srv.Handler())
	c := client.New(web.URL)
	made, err := c.CreateProjectSession(ctx, "agt_spawner", h.project)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CopyTranscript(ctx, crashSession, made.ID, []map[string]any{{"role": "user", "content": "hi"}}); err != nil {
		t.Fatal(err)
	}
	web.Close()

	// Leaving ends them for good, until the next use.
	for _, reason := range []string{"prompt_input_exit", "clear", "resume"} {
		h.end(crashSession, reason)
		want(crashSession, "after "+reason, "")
		restart()
		want(crashSession, "after "+reason+" and a restart", "")
		want(crashSession, "/guard", "pre once")
	}

	// A terminal that was killed told nothing: resuming says it. One that shows
	// the conversation still has them.
	restart()
	resume := map[string]string{SessionStartKey: "resume"}
	web = httptest.NewServer(h.srv.Handler())
	watching, leave := context.WithCancel(ctx)
	defer leave()
	stream, err := client.New(web.URL).StreamNotifications(watching, map[string]string{"terminal": "t1", "viewing": crashSession})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; len(h.srv.API.Viewed()) == 0 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	h.turn(crashSession, "resumed elsewhere", resume)
	want(crashSession, "here", "pre pre")
	leave()
	stream.Close()
	web.Close()
	restart()
	h.turn(crashSession, "resumed", resume)
	want(crashSession, "after the resume", "")
	want(made.ID, "in the copy", "pre")
}
