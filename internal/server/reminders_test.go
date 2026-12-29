package server

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

func (w *wakeHarness) remind(sid string, r runtime.Reminder) (map[string]any, error) {
	w.t.Helper()
	do := w.srv.schedules.reminders(w.tasks(sid)[0])
	if do == nil {
		w.t.Fatal("no reminders here")
	}
	return do(context.Background(), &r)
}

// background puts a session on the agents hub's list, or takes it off.
func (w *wakeHarness) background(sid string, on bool) {
	w.t.Helper()
	editSession(w.t, w.srv, sid, func(s *core.Session) { s.Background = on })
}

// editSession changes a stored session. The server may change it at the same
// time, also just after a turn has ended.
func editSession(t *testing.T, srv *Server, sid string, change func(*core.Session)) {
	t.Helper()
	if !srv.executor.changeSession(context.Background(), sid, change) {
		t.Fatal("the session was not changed")
	}
}

// inBackground is the metadata of a session that works without a terminal.
var inBackground = map[string]string{InteractiveKey: "true", runtime.UnattendedKey: "true"}

// /loop without an interval: the model says when the same prompt comes back,
// until it ends the loop.
func TestLoopSetsItsOwnPace(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		last := req.Messages[len(req.Messages)-1]
		if last.Role != model.RoleUser {
			return say("done")
		}
		asked = append(asked, last.Content)
		args := `{"action":"next","in_seconds":120,"reason":"CI runs"}`
		if len(asked) == 2 {
			args = `{"action":"stop"}`
		}
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c", Name: "reminder", Arguments: args}}}}, nil
	})
	w.srv.schedules.start()
	sid := waitTask(t, w.srv, w.mustSubmit("", "/proactive check CI", inBackground)).SessionID
	w.quiet(sid)
	list, _ := w.srv.schedules.List(t.Context())
	if len(list) != 1 || list[0].Prompt != "/proactive check CI" || list[0].Reminder != core.ReminderWake || list[0].ExpiresAt == nil {
		t.Fatalf("%+v", list)
	}
	w.background(sid, true)
	w.clock.Advance(119 * time.Second)
	if n := len(w.tasks(sid)); n != 1 {
		t.Fatalf("%d turns too early", n)
	}
	w.clock.Advance(time.Second)
	eventually(t, "the second turn", func() bool {
		w.clock.Advance(0)
		l, _ := w.srv.schedules.List(t.Context())
		return len(w.tasks(sid)) == 2 && len(l) == 0
	})
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 2 || !strings.Contains(asked[1], "check CI") || !strings.Contains(asked[1], "action next") {
		t.Errorf("%q", asked)
	}
	second := w.tasks(sid)[1]
	if second.Metadata[InteractiveKey] != "true" || second.Metadata[core.MetaReminder] == "" || second.Metadata[NoApprovalQueueKey] != "" {
		t.Errorf("not a turn like the person's own: %v", second.Metadata)
	}
}

// What is due while the conversation is closed does not run, and is not made
// up for.
func TestRemindersWaitForTheConversation(t *testing.T) {
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") })
	w.srv.schedules.start()
	sid := w.session(inBackground) // a turn that came from another session has that too
	w.background(sid, true)
	w.background(sid, false) // stopped, or never there
	for _, r := range []runtime.Reminder{{Action: "create", Prompt: "again", EverySeconds: 300}, {Action: "create", Prompt: "once", InSeconds: 60}} {
		if _, err := w.remind(sid, r); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := w.srv.schedules.Active(t.Context()); n != 0 {
		t.Errorf("%d reminders of a closed conversation keep the daemon up", n)
	}
	list, _ := w.srv.schedules.List(t.Context())
	if len(list) != 2 || !strings.Contains(list[0].StatusReason, "conversation is open") {
		t.Errorf("listed as if it ran: %+v", list)
	}
	w.background(sid, true)
	if list, _ = w.srv.schedules.List(t.Context()); list[0].StatusReason != "" {
		t.Errorf("open again: %q", list[0].StatusReason)
	}
	w.background(sid, false)
	for range 12 {
		w.clock.Advance(time.Minute)
	}
	list, _ = w.srv.schedules.List(t.Context())
	if len(w.tasks(sid)) != 1 || len(list) != 1 || list[0].Prompt != "again" || !list[0].NextAt.After(w.clock.Now()) {
		t.Fatalf("%d turns, %+v", len(w.tasks(sid)), list)
	}
}

func TestReminderLimits(t *testing.T) {
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") })
	sid, other := w.session(interactive), w.session(interactive)
	for _, r := range []runtime.Reminder{
		{Action: "create", Prompt: "p"}, {Action: "create", Prompt: "p", EverySeconds: 59}, {Action: "create", InSeconds: 60},
		{Action: "next", InSeconds: 120}, {Action: "delete", ID: "sch_x"}, {Action: "nap"},
	} {
		if _, err := w.remind(sid, r); err == nil {
			t.Errorf("%+v is taken", r)
		}
	}
	id := ""
	for i := range maxReminders + 1 {
		out, err := w.remind(sid, runtime.Reminder{Action: "create", Prompt: "p", Daily: "09:00"})
		if (err != nil) != (i == maxReminders) {
			t.Fatalf("reminder %d: %v", i+1, err)
		}
		if err == nil {
			id = out["id"].(string)
		}
	}
	if _, err := w.remind(other, runtime.Reminder{Action: "delete", ID: id}); err == nil {
		t.Error("deleted another conversation's reminder")
	}
	if _, err := w.remind(sid, runtime.Reminder{Action: "delete", ID: id}); err != nil {
		t.Error(err)
	}
	w.schedule(core.ScheduleRequest{EverySeconds: 60}) // they do not use up the person's own
	if w.srv.schedules.reminders(&core.Task{}) != nil {
		t.Error("a run that nobody comes back to has reminders")
	}
	t.Setenv("ONLYBASH_DISABLE_CRON", "1")
	if w.srv.schedules.reminders(w.tasks(sid)[0]) != nil {
		t.Error("ONLYBASH_DISABLE_CRON is not read")
	}
}

// A reminder is the model's: it starts no skill that is only the person's.
// /ship and /steward stay in the list to say so (TestOnlyATypedLineStartsShip).
func TestReminderSkills(t *testing.T) {
	list := skills.WithBundled([]skills.Skill{{Name: "deploy", UserInvocable: true}, {Name: "check", UserInvocable: true, ModelInvocable: true}}, nil)
	var names []string
	for _, s := range reminderSkills(list) {
		names = append(names, s.Name)
	}
	if got := strings.Join(names, " "); got != "check loop proactive ship steward" {
		t.Error(got)
	}
}

// A copy of the conversation sees the tool, for the provider's cache, and
// cannot set anything with it.
func TestForkSetsNoReminder(t *testing.T) {
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") })
	from := &core.Task{SessionID: "ses_1", Metadata: map[string]string{InteractiveKey: "true"}}
	child := &core.Task{SessionID: "ses_2", ParentTaskID: "tsk_1", Metadata: forkMetadata(from)}
	do := w.srv.schedules.reminders(child)
	if do == nil {
		t.Fatal("the tool is missing")
	}
	if _, err := do(t.Context(), &runtime.Reminder{Action: "create", Prompt: "p", EverySeconds: 300}); err == nil {
		t.Error("a subagent set a reminder")
	}
	if l, _ := w.srv.schedules.List(t.Context()); len(l) != 0 {
		t.Errorf("%+v", l)
	}
}
