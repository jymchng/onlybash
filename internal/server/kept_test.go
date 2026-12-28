//go:build unix

package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

func said(text string) core.Event {
	return core.Event{Type: "model.delta", Data: map[string]any{"text": text}}
}

var turnStarted = core.Event{Type: "turn.start", Data: map[string]any{}}

// cutServer is a server whose predecessor died in tsk_cut with the given log and
// conversation.
func cutServer(t *testing.T, p model.Provider, entries []runtime.TranscriptEntry, events ...core.Event) (*Server, *core.Task, []runtime.TranscriptEntry) {
	t.Helper()
	dir := t.TempDir()
	first := crashServer(t, dir, model.NewFake(nil), nil)
	crashSeed(t, first)
	crashTask(t, first, "tsk_cut", "deploy it")
	put(t, first.Store, "tsk_cut", events...)
	path := filepath.Join(dir, "sessions", crashSession, "memory", "transcript.json")
	s, err := first.Store.GetSession(context.Background(), crashSession)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.executor.workspace(s); err != nil {
		t.Fatal(err)
	}
	tr := runtime.NewTranscript(path)
	for _, e := range entries {
		e.Timestamp = core.Now()
		tr.Append(e)
	}
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}
	if err := first.Store.(*store.Memory).Save(); err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	srv := crashServer(t, dir, p, func(o *Options) { o.Interrupted = "The daemon died." })
	task, err := srv.Store.GetTask(context.Background(), "tsk_cut")
	if err != nil {
		t.Fatal(err)
	}
	tr = runtime.NewTranscript(path)
	if err := tr.Load(); err != nil {
		t.Fatal(err)
	}
	return srv, task, tr.Entries()
}

func shape(entries []runtime.TranscriptEntry) string {
	var parts []string
	for _, e := range entries {
		text := e.Content
		if e.Shown != nil && len(e.Shown.Notices) > 0 {
			text = "[" + e.Shown.Notices[0].Text + ": " + e.Shown.Notices[0].Detail + "]"
		}
		if e.Stopped {
			text += " (stopped)"
		}
		parts = append(parts, e.Role+": "+text)
	}
	return strings.Join(parts, " | ")
}

// Card #479: what a person saw of a turn is in the conversation after the daemon
// was killed in it, and once.
func TestACutTurnIsKept(t *testing.T) {
	prompt := runtime.TranscriptEntry{Role: "user", Content: "deploy it", TaskID: "tsk_cut"}
	call := runtime.TranscriptEntry{Role: "assistant", Content: "I run it.", ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"make"}`}}}
	result := runtime.TranscriptEntry{Role: "tool", Content: "ok", ToolCallID: "c1", Name: "bash"}
	for name, c := range map[string]struct {
		entries []runtime.TranscriptEntry
		events  []core.Event
		want    string
	}{
		"before the request":         {[]runtime.TranscriptEntry{prompt}, []core.Event{runStarted, turnStarted}, "user: deploy it (stopped)"},
		"before the prompt was kept": {nil, []core.Event{runStarted}, "user: deploy it (stopped)"},
		"in the answer": {[]runtime.TranscriptEntry{prompt}, []core.Event{runStarted, turnStarted, said("Line one.\n"), said("Line t")},
			"user: deploy it | assistant: Line one.\nLine t (stopped)"},
		"an attempt that was withdrawn": {[]runtime.TranscriptEntry{prompt}, []core.Event{runStarted, turnStarted, said("Old"), {Type: "model.restart", Data: map[string]any{}}, said("New")},
			"user: deploy it | assistant: New (stopped)"},
		"in a command": {[]runtime.TranscriptEntry{prompt}, []core.Event{runStarted, turnStarted, said("I run it."), started("c1", "make"), ended("c1", "ok"), started("c2", "git push")},
			"user: deploy it | assistant: I run it. | user: [The daemon ended before the result of 2 calls was kept: may not have finished: git push · finished: make] (stopped)"},
		"in a later answer": {[]runtime.TranscriptEntry{prompt, call, result}, []core.Event{runStarted, turnStarted, said("I run it."), started("c1", "make"), ended("c1", "ok"), turnStarted, said("I run it.")},
			"user: deploy it | assistant: I run it. | tool: ok | assistant: I run it. (stopped)"},
	} {
		t.Run(name, func(t *testing.T) {
			p := answers(1)
			srv, task, got := cutServer(t, p, c.entries, c.events...)
			if s := shape(got); s != c.want {
				t.Fatalf("got  %s\nwant %s", s, c.want)
			}
			if !store.Interrupted(task) {
				t.Fatalf("%s %q", task.State, task.Error)
			}
			if last := crashTurn(t, srv, p, "tsk_next"); last != "continue" { // told in its place, not again
				t.Fatalf("the next turn was sent %q", last)
			}
		})
	}
}

// Card #479: the log keeps the end of a long answer only. All of it was shown.
func TestALongCutAnswerIsKeptWhole(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	srv := crashServer(t, dir, model.NewFake(nil), nil)
	crashSeed(t, srv)
	crashTask(t, srv, "tsk_cut", "tell me")
	task, _ := srv.Store.GetTask(ctx, "tsk_cut")
	s, _ := srv.Store.GetSession(ctx, crashSession)
	tell := func(from, to int) (all string) {
		srv.executor.recordEvent(ctx, task, s, turnStarted)
		for i := from; i < to; i++ {
			line := fmt.Sprintf("Line %d.\n", i)
			srv.executor.recordEvent(ctx, task, s, said(line))
			all += line
		}
		return all
	}
	srv.executor.recordEvent(ctx, task, s, runStarted)
	first := tell(0, 900)
	path := filepath.Join(dir, "sessions", crashSession, "memory", "transcript.json")
	tr := runtime.NewTranscript(path)
	tr.Append(runtime.TranscriptEntry{Role: "user", Content: "tell me", TaskID: "tsk_cut"})
	tr.Append(runtime.TranscriptEntry{Role: "assistant", Content: strings.TrimSpace(first)})
	second := tell(900, 1900)
	srv.executor.flushEvents("tsk_cut")
	if err := errors.Join(tr.Save(), srv.Store.(*store.Memory).Save(), srv.Close()); err != nil {
		t.Fatal(err)
	}
	again := crashServer(t, dir, answers(0), nil)
	if err := tr.Load(); err != nil {
		t.Fatal(err)
	}
	if got := tr.Entries(); len(got) != 3 || got[2].Content != second || !got[2].Stopped {
		t.Fatalf("%d entries, the last with %d of %d bytes", len(got), len(got[len(got)-1].Content), len(second))
	}
	events, _ := again.Store.ListEvents(ctx, "tsk_cut", 0, 0)
	if part := events[len(events)-1].Data["partial_output"]; part != second {
		t.Errorf("a client that prints is given %.40q", part)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "sessions", crashSession, "answer-*")); left != nil {
		t.Error(left)
	}
}

// Card #479: a turn that had ended is not said to have failed because the daemon
// died before its last save.
func TestATurnThatEndedKeepsItsEnd(t *testing.T) {
	done := core.Event{Type: "task.completed", Data: map[string]any{"output": "All done."}}
	entries := []runtime.TranscriptEntry{{Role: "user", Content: "deploy it", TaskID: "tsk_cut"}, {Role: "assistant", Content: "All done."}}
	srv, task, got := cutServer(t, answers(0), entries, runStarted, turnStarted, said("All done."), done)
	if task.State != core.TaskCompleted || task.Result != "All done." || task.Error != "" || task.FinishedAt == nil {
		t.Errorf("%s %q %q", task.State, task.Result, task.Error)
	}
	if s := shape(got); s != "user: deploy it | assistant: All done." {
		t.Error(s)
	}
	events, err := srv.Store.ListEvents(context.Background(), "tsk_cut", 0, 0)
	if err != nil || events[len(events)-1].Type != "task.completed" {
		t.Errorf("%v %v", events, err)
	}
	_, task, _ = cutServer(t, answers(0), entries, runStarted, turnStarted, said("All done."), done, runStarted)
	if !store.Interrupted(task) {
		t.Errorf("resumed and cut: %s", task.State)
	}
}
