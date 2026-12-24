package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// The list of /rewind shows a pasted text that begins like a skill's prompt as
// it is.
func TestRewindListsAPastedCommandMark(t *testing.T) {
	w := newHarnessWith(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") }, Options{})
	sid := w.session(interactive)
	const pasted = "<command-name>/x</command-name>\nwhat does this mean?"
	waitTask(t, w.srv, w.mustSubmit(sid, pasted, interactive))
	w.quiet(sid)
	info, err := (&rewinder{w.srv}).RewindInfo(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if last := info.Prompts[len(info.Prompts)-1].Text; last != pasted {
		t.Errorf("listed as %q", last)
	}
}
