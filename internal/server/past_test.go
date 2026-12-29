//go:build !windows

package server

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Card #515: what /insights reads is for a turn that a person typed here.
func TestPastIsForThePerson(t *testing.T) {
	c := newCleaner(t, store.NewMemory())
	c.ext = &extensions{localProjects: true}
	in := func(dir string, more ...string) func(*core.Session, *core.Task) {
		return func(_ *core.Session, k *core.Task) {
			k.Metadata = map[string]string{ProjectDirKey: dir}
			for _, m := range more {
				k.Metadata[m] = "true"
			}
		}
	}
	here, there := t.TempDir(), t.TempDir()
	c.session("ses_here", day, in(here))
	c.session("ses_there", 2*day, in(there))
	c.session("ses_unsaved", day, in(here, "no_session_persistence"))
	turn := func(key string) *core.Task {
		k := &core.Task{Metadata: map[string]string{ProjectDirKey: here}}
		if key != "" {
			k.Metadata[key] = "x"
		}
		return k
	}
	for all, want := range map[bool][]string{true: {"ses_here", "ses_there"}, false: {"ses_here"}} {
		list, err := c.executor.past(turn(""))(context.Background(), all, c.now.Add(-20*day))
		c.must(err)
		if len(list) != len(want) || !slices.EqualFunc(list, want, func(p runtime.Past, id string) bool { return strings.Contains(p.Path, id) }) {
			t.Errorf("everywhere %v: %v", all, list)
		}
	}
	for _, key := range []string{core.MetaFromProgram, "message_from", core.MetaWake, core.MetaSchedule, core.MetaWorkflowRunID, SpawnedBySessionKey} {
		if c.executor.past(turn(key)) != nil {
			t.Errorf("%s: a turn that nobody typed gets the conversations", key)
		}
	}
	sub := turn("")
	sub.ParentTaskID = "tsk_x"
	if c.executor.past(sub) != nil {
		t.Error("a subagent gets the conversations")
	}
}
