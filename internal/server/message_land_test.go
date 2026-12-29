package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
)

// A turn begins just after the session looked idle, so the message's own turn
// is refused. It joins that turn, with the limit that holds there, both from an
// agent and through the socket; before, it was lost.
func TestMessageMeetsATurnThatBegins(t *testing.T) {
	for name, c := range map[string]struct {
		sender, before, begins core.PermissionMode
		never                  bool // no task comes to be seen
		over                   bool // the turn ends before it is seen
		want                   string
	}{
		"same mode":           {sender: core.PermAuto, before: core.PermAuto, begins: core.PermAuto, want: "queued"},
		"no longer looser":    {sender: core.PermManual, before: core.PermAuto, begins: core.PermManual, want: "queued"},
		"looser":              {sender: core.PermPlan, before: core.PermBypass, begins: core.PermBypass},
		"looser than before":  {sender: core.PermManual, before: core.PermManual, begins: core.PermBypass},
		"over again":          {sender: core.PermPlan, before: core.PermAuto, begins: core.PermAuto, over: true, want: "started"},
		"not seen":            {sender: core.PermAuto, before: core.PermAuto, begins: core.PermAuto, never: true, want: "queued"},
		"not seen and looser": {sender: core.PermPlan, before: core.PermAuto, begins: core.PermAuto, never: true},
	} {
		for _, way := range []string{"send_message", "socket"} {
			t.Run(name+", "+way, func(t *testing.T) {
				srv, _ := socketHarness(t, []model.FakeTurn{{Text: "ok"}})
				ctx := context.Background()
				agent, _ := seedAgentAndTask(t, srv, "x")
				task := func(id, session string, state core.TaskState) *core.Task {
					return &core.Task{ID: "tsk_" + id, AgentID: agent.ID, SessionID: session, State: state, Input: "in", Execution: agent.Execution, CreatedAt: core.Now(), Version: 1}
				}
				mk := func(id string, mode core.PermissionMode, state core.TaskState) (*core.Session, *core.Task) {
					s := &core.Session{ID: "ses_" + id, AgentID: agent.ID, Title: id, MachineID: "machine-test", Status: "active", CreatedAt: core.Now(), UpdatedAt: core.Now(), Version: 1}
					tk := task(id, s.ID, state)
					if srv.Store.CreateSession(ctx, s) != nil || srv.Store.CreateTask(ctx, tk) != nil || srv.modes.Set(s.ID, mode) != nil {
						t.Fatal("no session")
					}
					return s, tk
				}
				me, mine := mk("me", c.sender, core.TaskRunning)
				other, _ := mk("other", c.before, core.TaskCompleted)

				begins := task("begins", other.ID, core.TaskRunning)
				srv.turns.began(other.ID, begins)
				seen := make(chan struct{})
				go func() {
					defer close(seen)
					time.Sleep(40 * time.Millisecond)
					if c.over {
						srv.turns.ended(other.ID, begins.ID)
					} else if !c.never && (srv.modes.Set(other.ID, c.begins) != nil || srv.Store.CreateTask(ctx, begins) != nil) {
						t.Error("no turn")
					}
				}()
				status, id, failed := "", "", ""
				if way == "socket" {
					resp := srv.ctl.send(ctx, other.ID, ctlsock.Request{Message: "do it", Mode: string(c.sender)})
					status, id, failed = resp.Status, resp.TaskID, resp.Error
				} else if d, err := (&messenger{exec: srv.executor, task: mine, session: me}).Send(ctx, "other", "do it"); err != nil {
					failed = err.Error()
				} else {
					status, id = d.Status, d.TaskID
				}
				<-seen
				if status != c.want || (failed == "") != (c.want != "") {
					t.Fatalf("status %q, error %q, want %q", status, failed, c.want)
				}
				if c.want == "" && !c.never && !strings.Contains(failed, string(core.PermBypass)) {
					t.Errorf("the reason is not the turn's mode: %s", failed)
				}
				if queued := srv.shells.NextMessage(other.ID) != nil; queued != (c.want == "queued") {
					t.Errorf("queued: %v", queued)
				}
				if c.want == "started" {
					if got := runPermissionMode(srv.executor, waitTask(t, srv, id), other); got != c.sender {
						t.Errorf("the turn is in %s", got)
					}
				}
			})
		}
	}
}
