package server

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// inMode is a conversation in the background in that mode.
func (w *wakeHarness) inMode(mode core.PermissionMode) string {
	w.t.Helper()
	meta := maps.Clone(inBackground)
	meta["settings"] = `{"permissions":{"allow":["Bash"]}}`
	sid := w.session(meta)
	w.background(sid, true)
	if err := w.srv.modes.Set(sid, mode); err != nil {
		w.t.Fatal(err)
	}
	return sid
}

// sent lands a message of an agent in the mode sender.
func (w *wakeHarness) sent(sid, text string, sender core.PermissionMode) *landing {
	w.t.Helper()
	r := &recipient{Recipient: runtime.Recipient{Name: "x", SessionID: sid}}
	if err := w.srv.executor.lookAgain(w.t.Context(), r); err != nil {
		w.t.Fatal(err)
	}
	at, err := w.srv.executor.land(w.t.Context(), r, sender, &runtime.SessionMessage{Text: text, From: "ses_x"})
	if err != nil {
		w.t.Fatal(err)
	}
	return at
}

func (w *wakeHarness) modeOf(k *core.Task) core.PermissionMode {
	w.t.Helper()
	sess, err := w.srv.Store.GetSession(w.t.Context(), k.SessionID)
	if err != nil {
		w.t.Fatal(err)
	}
	return runPermissionMode(w.srv.executor, k, sess)
}

// What a limited turn leaves to run later has its limits then, and so has what
// that one leaves.
func TestReminderKeepsTheLimitsOfItsTurn(t *testing.T) {
	for _, c := range []struct {
		name               string
		sender, mode, then core.PermissionMode
		chosen             bool // the person chose the mode while a workflow ran
		want               core.PermissionMode
	}{
		{name: "limited", sender: core.PermDontAsk, mode: core.PermBypass, then: core.PermBypass, want: core.PermDontAsk},
		{name: "the same mode, a looser one later", sender: core.PermManual, mode: core.PermManual, then: core.PermBypass, want: core.PermManual},
		{name: "a stricter one later", sender: core.PermManual, mode: core.PermBypass, then: core.PermPlan, want: core.PermPlan},
		{name: "chosen during a workflow that is over", sender: core.PermDontAsk, mode: core.PermBypass, then: core.PermBypass, chosen: true, want: core.PermDontAsk},
		{name: "a sender without a limit", sender: core.PermBypass, mode: core.PermBypass, then: core.PermBypass, want: core.PermBypass},
		{name: "the person's own", mode: core.PermManual, then: core.PermBypass, want: core.PermBypass},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") })
			w.srv.schedules.start()
			sid := w.inMode(c.mode)
			from := w.tasks(sid)[0]
			if c.sender != "" {
				from = waitTask(t, w.srv, w.sent(sid, "do it", c.sender).taskID)
				from.Metadata[core.MetaSkillsGrantNothing] = "true" // as a program's prompt has it
			}
			w.quiet(sid)
			for range 2 {
				do := w.srv.schedules.reminders(from)
				if do == nil {
					t.Fatal("no reminders here")
				}
				if _, err := do(t.Context(), &runtime.Reminder{Action: "create", Prompt: "later", InSeconds: 60}); err != nil {
					t.Fatal(err)
				}
				set := w.srv.modes.Set
				if c.chosen {
					set = w.srv.modes.SetDuringWorkflow
				}
				if err := set(sid, c.then); err != nil {
					t.Fatal(err)
				}
				n := len(w.tasks(sid))
				w.clock.Advance(60 * time.Second)
				eventually(t, "the reminder's turn", func() bool {
					w.clock.Advance(0)
					ts := w.tasks(sid)
					return len(ts) > n && ts[n].State.Terminal()
				})
				from = w.tasks(sid)[n]
				if got := w.modeOf(from); got != c.want || from.Metadata[core.MetaReminder] == "" {
					t.Fatalf("it ran in %s, want %s: %v", got, c.want, from.Metadata)
				}
				if got := from.Metadata[core.MetaSkillsGrantNothing] != ""; got != (c.sender != "") {
					t.Errorf("skills grant nothing: %v", got)
				}
				w.quiet(sid)
			}
		})
	}
}

// A message that waits is read by no turn in a looser mode than its sender's. It
// gets one of its own after that.
func TestAWaitingMessageKeepsItsLimit(t *testing.T) {
	for _, c := range []struct {
		name   string
		sender core.PermissionMode
		posted bool // into the inbox of the turn, as from another computer
		tool   bool // stopped while a command runs, not in a request
		own    bool
	}{
		{"limited", core.PermDontAsk, false, false, true},
		{"limited, in a command", core.PermDontAsk, false, true, true},
		{"limited, from another computer", core.PermDontAsk, true, false, true},
		{"limited, from another computer, in a command", core.PermDontAsk, true, true, true},
		{"no limit", core.PermBypass, false, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			running := make(chan struct{}, 1)
			w := newHarnessWith(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
				if c.tool && strings.Contains(lastMessage(req), "long work") {
					return toolCall("c1", "bash", map[string]any{"command": "exec sleep 60"}), nil
				}
				if strings.Contains(lastMessage(req), "long work") {
					running <- struct{}{}
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return say("answer to " + lastMessage(req))
			}, Options{Store: store.NewMemory()})
			sid := w.inMode(core.PermBypass)
			w.quiet(sid)
			first := w.sent(sid, "long work", c.sender).taskID
			if c.tool {
				eventually(t, "the command", func() bool { return len(parentEvents(t, w.srv, first, "tool.start")) > 0 })
				time.Sleep(200 * time.Millisecond)
				ends := parentEvents(t, w.srv, first, "tool.end")
				if len(ends) > 0 && strings.Contains(fmt.Sprint(ends[0].Data), "Cannot fork") {
					t.Skip("no process is left for a shell on this computer")
				}
			} else {
				<-running
			}
			if c.posted {
				if !w.srv.shells.PostUserMessage(sid, runtime.UserMessage{ID: "msg_1", Text: "for later", TaskID: first, NotTyped: true, From: "ses_x"}) {
					t.Fatal("not taken")
				}
			} else if at := w.sent(sid, "for later", c.sender); at.status != "queued" {
				t.Fatalf("%+v", at)
			}
			w.srv.executor.Cancel(first)
			waitTask(t, w.srv, first)
			w.quiet(sid)
			eventually(t, "tries over", func() bool { return w.srv.turns.pending() == 0 && w.srv.shells.NextMessage(sid) != nil })
			if err := w.srv.modes.SetDuringWorkflow(sid, core.PermBypass); err != nil { // one that is over
				t.Fatal(err)
			}
			id := w.mustSubmit(sid, "go on", inBackground)
			if got := waitTask(t, w.srv, id); strings.Contains(got.Result, "for later") == c.own || got.State != core.TaskCompleted {
				t.Fatalf("the person's turn: %s %q", got.State, got.Result)
			}
			if !c.own {
				return
			}
			eventually(t, "a turn of its own", func() bool {
				ts := w.messageTurns(sid)
				return len(ts) == 2 && ts[1].State.Terminal()
			})
			k := w.messageTurns(sid)[1]
			if got := w.modeOf(k); got != c.sender || !strings.Contains(k.Result, "for later") {
				t.Errorf("it ran in %s: %q", got, k.Result)
			}
		})
	}
}
