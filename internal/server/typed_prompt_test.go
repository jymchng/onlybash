package server

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// The list of /rewind has what was typed, without the note of plan mode, and a
// turn that nobody typed by its notice.
func TestRewindListsWhatWasTyped(t *testing.T) {
	var sent string
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		sent = lastMessage(req)
		return say("ok")
	})
	sid := w.session(interactive)
	if err := w.srv.modes.Set(sid, core.PermPlan); err != nil {
		t.Fatal(err)
	}
	last := func() string {
		t.Helper()
		w.quiet(sid)
		if !strings.Contains(sent, "Plan mode is on") {
			t.Errorf("the model got %q", sent)
		}
		info, err := (&rewinder{w.srv}).RewindInfo(context.Background(), sid, false)
		if err != nil {
			t.Fatal(err)
		}
		return info.Prompts[len(info.Prompts)-1].Text
	}
	waitTask(t, w.srv, w.mustSubmit(sid, "why?", interactive))
	if got := last(); got != "why?" {
		t.Errorf("listed as %q", got)
	}
	w.srv.shells.AgentEnded(sid, "Build is red\nsee the log")
	waitTask(t, w.srv, w.mustSubmit(sid, core.WakeAgentInput, interactive))
	if got := last(); got != "Build is red" {
		t.Errorf("a wake: %q", got)
	}
}

// The list of /rewind shows a pasted text that begins like a skill's prompt as
// it is.
func TestRewindListsAPastedCommandMark(t *testing.T) {
	w := newHarnessWith(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") }, Options{})
	sid := w.session(interactive)
	const pasted = "<command-name>/x</command-name>\nwhat does this mean?"
	waitTask(t, w.srv, w.mustSubmit(sid, pasted, interactive))
	w.quiet(sid)
	info, err := (&rewinder{w.srv}).RewindInfo(context.Background(), sid, false)
	if err != nil {
		t.Fatal(err)
	}
	if last := info.Prompts[len(info.Prompts)-1].Text; last != pasted {
		t.Errorf("listed as %q", last)
	}
}
