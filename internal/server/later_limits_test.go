package server

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// inMode is a conversation in the background in that mode.
func (w *wakeHarness) inMode(mode core.PermissionMode) string {
	w.t.Helper()
	sid := w.session(inBackground)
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
