package server

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
)

// The limit of a turn that an agent or its program started holds for what
// follows from it: the next message of an agent, and a turn that begins by
// itself. What the person sends has no limit.
func TestTheLimitHoldsForWhatFollows(t *testing.T) {
	for name, meta := range map[string]map[string]string{
		"a program's prompt": {core.MetaFromProgram: "true", metaModeCeiling: "dontAsk"},
		"an agent's message": {"message_from": "ses_narrow", metaModeCeiling: "dontAsk"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			w := newWakeHarness(t, func(_ context.Context, _ model.Request) (*model.Response, error) { return say("ok") })
			mode := func(k *core.Task) core.PermissionMode {
				sess, err := w.srv.Store.GetSession(ctx, k.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				return runPermissionMode(w.srv.executor, k, sess)
			}
			begin := func(mode core.PermissionMode) string {
				sid := w.session(map[string]string{InteractiveKey: "true"})
				w.quiet(sid)
				if err := w.srv.modes.Set(sid, mode); err != nil {
					t.Fatal(err)
				}
				return sid
			}
			// limited adds such a turn, which has ended.
			limited := func(sid string) {
				k := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: w.agent.ID, SessionID: sid, State: core.TaskCompleted, Input: "in",
					Execution: w.agent.Execution, CreatedAt: core.Now(), Version: 1, Metadata: map[string]string{InteractiveKey: "true"}}
				for key, v := range meta {
					k.Metadata[key] = v
				}
				if err := w.srv.Store.CreateTask(ctx, k); err != nil {
					t.Fatal(err)
				}
			}
			ctl := &controlSockets{srv: w.srv}
			narrow, loose := begin(core.PermDontAsk), begin(core.PermBypass)
			agents := context.WithValue(ctx, speakerKey{}, speaker{why: fromCommand, session: narrow})

			limited(loose)
			for _, which := range []string{"next", "one after"} {
				resp := ctl.send(agents, loose, ctlsock.Request{Op: "send", Message: "do it"})
				if !resp.OK {
					t.Fatalf("%+v", resp)
				}
				if got := mode(waitTask(t, w.srv, resp.TaskID)); got != core.PermDontAsk {
					t.Errorf("the %s message's turn is in %s", which, got)
				}
				w.quiet(loose)
			}
			for range 2 {
				before := len(w.wakes(loose))
				w.srv.shells.NotifyWake(loose, "a shell ended", core.Notice{})
				w.clock.Advance(wakeSpacing + wakeGather)
				eventually(t, "the wake", func() bool { k := w.wakes(loose); return len(k) == before+1 && k[before].State.Terminal() })
				if got := mode(w.wakes(loose)[before]); got != core.PermDontAsk {
					t.Errorf("a turn that began by itself is in %s", got)
				}
				w.quiet(loose)
			}
			resp := ctl.send(ctx, loose, ctlsock.Request{Op: "send", Message: "do it"})
			if got := mode(waitTask(t, w.srv, resp.TaskID)); got != core.PermBypass {
				t.Errorf("the person's message's turn is in %s", got)
			}
			w.quiet(loose)
			limited(loose)
			time.Sleep(5 * time.Millisecond) // the order of turns is by milliseconds
			id := w.mustSubmit(loose, "go on", map[string]string{InteractiveKey: "true"})
			if got := mode(waitTask(t, w.srv, id)); got != core.PermBypass {
				t.Errorf("the person's prompt runs in %s", got)
			}
			w.quiet(loose)
			before := len(w.wakes(loose))
			w.srv.shells.NotifyWake(loose, "a shell ended", core.Notice{})
			w.clock.Advance(wakeSpacing + wakeGather)
			eventually(t, "the wake", func() bool { k := w.wakes(loose); return len(k) == before+1 && k[before].State.Terminal() })
			if got := mode(w.wakes(loose)[before]); got != core.PermBypass {
				t.Errorf("after the person's prompt a turn that began by itself is in %s", got)
			}
		})
	}
}
