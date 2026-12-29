package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A message starts no turn in a looser permission mode than its sender's, and
// joins none.
func TestMessageStartsNothingLooser(t *testing.T) {
	const same = core.PermissionMode("")
	for _, c := range []struct {
		sender, theirs, gets core.PermissionMode
		refused, busy        bool
		chosen               bool // by the person, during a workflow there
	}{
		{sender: core.PermPlan, theirs: core.PermBypass, gets: core.PermPlan},
		{sender: core.PermManual, theirs: core.PermAuto, gets: core.PermManual},
		{sender: core.PermAuto, theirs: core.PermManual, gets: same},
		{sender: core.PermAuto, theirs: core.PermAuto, gets: same},
		{sender: core.PermDontAsk, theirs: core.PermAuto, gets: core.PermDontAsk},
		{sender: core.PermPlan, theirs: core.PermAuto, chosen: true, refused: true},
		{sender: core.PermAuto, theirs: core.PermManual, chosen: true, gets: same},
		{sender: core.PermPlan, theirs: core.PermAuto, busy: true, refused: true},
		{sender: core.PermAuto, theirs: core.PermAuto, busy: true},
	} {
		srv, _ := socketHarness(t, []model.FakeTurn{{Text: "ok"}, {Text: "ok"}, {Text: "ok"}, {Text: "ok"}})
		exec, ctx := srv.executor, context.Background()
		agent, _ := seedAgentAndTask(t, srv, "x")
		mk := func(id string, mode core.PermissionMode, state core.TaskState) (*core.Session, *core.Task) {
			s := &core.Session{ID: "ses_" + id, AgentID: agent.ID, Title: id, MachineID: "machine-test", Status: "active", CreatedAt: core.Now(), UpdatedAt: core.Now(), Version: 1}
			tk := &core.Task{ID: "tsk_" + id, AgentID: agent.ID, SessionID: s.ID, State: state, Input: "in", Execution: agent.Execution, CreatedAt: core.Now(), Version: 1}
			if err := srv.Store.CreateSession(ctx, s); err != nil {
				t.Fatal(err)
			}
			if err := srv.Store.CreateTask(ctx, tk); err != nil {
				t.Fatal(err)
			}
			if err := srv.modes.Set(s.ID, mode); err != nil {
				t.Fatal(err)
			}
			return s, tk
		}
		me, mine := mk("me", c.sender, core.TaskRunning)
		state := core.TaskCompleted
		if c.busy {
			state = core.TaskRunning
		}
		other, _ := mk("other", c.theirs, state)
		if c.chosen {
			if err := srv.modes.SetDuringWorkflow(other.ID, c.theirs); err != nil {
				t.Fatal(err)
			}
		}
		m := &messenger{exec: exec, task: mine, session: me}
		d, err := m.Send(ctx, "other", "do it")
		if (err != nil) != c.refused {
			t.Fatalf("%+v: %+v %v", c, d, err)
		}
		if d != nil && !c.busy {
			waitTask(t, srv, d.TaskID)
		}
		if resp := srv.ctl.send(ctx, other.ID, ctlsock.Request{Message: "do it", Mode: string(c.sender)}); resp.OK == c.refused {
			t.Errorf("%+v, by the socket: %+v", c, resp)
		} else if resp.OK && !c.busy {
			waitTask(t, srv, resp.TaskID)
		}
		if c.refused || c.busy {
			continue
		}
		task := waitTask(t, srv, d.TaskID)
		want := c.gets
		if want == same {
			want = c.theirs
		}
		if got := runPermissionMode(exec, task, other); got != want || d.Mode != c.gets {
			t.Errorf("%+v: the turn is in %s, told %q", c, got, d.Mode)
		}
		// What goes on from that turn without the person stays in its mode.
		id, err := exec.startMessageTurn(ctx, &recipient{Recipient: runtime.Recipient{SessionID: other.ID}, agentID: agent.ID, last: task}, "a shell ended", "x")
		if err != nil {
			t.Fatal(err)
		}
		if got := runPermissionMode(exec, waitTask(t, srv, id), other); got != want {
			t.Errorf("%+v: it goes on in %s", c, got)
		}
		// The person's own mode there is as it was.
		if now, _ := srv.modes.Get(other.ID); now != c.theirs {
			t.Errorf("%+v: the session is in %s now", c, now)
		}
	}
}

// The session that started this one gets its answer in any mode.
func TestMessageToTheStarter(t *testing.T) {
	m := &messenger{session: &core.Session{SpawnedBy: &core.SpawnOrigin{SessionID: "ses_a"}}}
	if !m.answers(&recipient{Recipient: runtime.Recipient{SessionID: "ses_a"}}) || m.answers(&recipient{Recipient: runtime.Recipient{SessionID: "ses_b"}}) {
		t.Error("the session that started this one is not told apart")
	}
}

func TestLimitThere(t *testing.T) {
	for _, c := range []struct{ sender, theirs, limit core.PermissionMode }{
		{core.PermPlan, core.PermAuto, core.PermPlan},
		{core.PermManual, core.PermManual, ""},
		{core.PermAuto, core.PermManual, ""},
		{core.PermAuto, core.PermBypass, core.PermAuto},
		{core.PermDontAsk, core.PermAuto, core.PermManual},
		{core.PermBypass, "", ""},
		{core.PermAuto, "", core.PermAuto}, // a host that does not say
		{core.PermPlan, "", core.PermPlan},
	} {
		if got := limitThere(c.sender, c.theirs); got != c.limit {
			t.Errorf("%s to %q: %q", c.sender, c.theirs, got)
		}
	}
}
