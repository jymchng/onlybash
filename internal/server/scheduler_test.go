package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

func (w *wakeHarness) schedule(in core.ScheduleRequest) string {
	w.t.Helper()
	if in.Prompt == "" {
		in.Prompt = "check the deps"
	}
	if in.SessionID == "" && in.ProjectDir == "" {
		in.ProjectDir = w.t.TempDir()
	}
	v, err := w.srv.schedules.Create(context.Background(), in, false)
	if err != nil {
		w.t.Fatal(err)
	}
	return v.ID
}

func (w *wakeHarness) get(id string) *core.Schedule {
	w.t.Helper()
	s, err := w.srv.Store.GetSchedule(context.Background(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// settled lets the scheduler see that the last run is over.
func (w *wakeHarness) settled(id string) core.ScheduleRun {
	w.t.Helper()
	eventually(w.t, "run settled", func() bool {
		w.clock.Advance(0)
		last := w.get(id).LastRun()
		return last != nil && last.Finished()
	})
	return *w.get(id).LastRun()
}

// S63-4
func TestScheduleStartsNewSession(t *testing.T) {
	var prompt atomic.Value
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		prompt.Store(lastMessage(req))
		return say("ok")
	})
	w.srv.schedules.start()
	dir := t.TempDir()
	id := w.schedule(core.ScheduleRequest{Name: "deps", EverySeconds: 3600, ProjectDir: dir, Model: "fake-9", PermissionMode: "acceptEdits", Effort: "low", MaxTurns: 7})
	w.clock.Advance(59 * time.Minute)
	if n := len(w.get(id).Runs); n != 0 {
		t.Fatalf("%d runs before the first slot", n)
	}
	w.clock.Advance(time.Minute)
	run := w.settled(id)
	s := w.get(id)
	if run.Outcome != core.ScheduleRunCompleted || run.Missed != 0 || run.Manual || !s.NextAt.Equal(s.CreatedAt.Add(2*time.Hour)) {
		t.Fatalf("run %+v next %v", run, s.NextAt)
	}
	ctx := context.Background()
	sess, err := w.srv.Store.GetSession(ctx, run.SessionID)
	if err != nil || sess.Workspace != dir || sess.Model != "fake-9" || sess.Title != "deps" || !sess.Background || sess.SpawnedBy != nil {
		t.Fatalf("session %+v %v", sess, err)
	}
	k, err := w.srv.Store.GetTask(ctx, run.TaskID)
	if err != nil || k.SessionID != sess.ID || k.Execution.PermissionMode != core.PermAcceptEdits || k.Execution.MaxTurns != 7 ||
		k.Metadata[InteractiveKey] != "false" || k.Metadata[NoApprovalQueueKey] != "true" || k.Metadata["effort"] != "low" || k.Metadata[core.MetaSchedule] != id {
		t.Fatalf("task %+v %v", k, err)
	}
	if prompt.Load() != "check the deps" {
		t.Fatalf("an on-time prompt is sent as written: %q", prompt.Load())
	}
	// Its background work wakes nobody: no person is in that session.
	w.srv.shells.AgentEnded(sess.ID, "done")
	w.clock.Advance(time.Minute)
	if len(w.wakes(sess.ID)) != 0 {
		t.Fatal("a schedule's own session was woken")
	}
}

func TestScheduleInExistingSession(t *testing.T) {
	block := make(chan struct{})
	var overlap atomic.Int32
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if overlap.Add(1) > 1 {
			t.Error("two turns of one session overlap")
		}
		defer overlap.Add(-1)
		if strings.Contains(lastMessage(req), "check the deps") {
			select {
			case <-block:
			case <-ctx.Done():
			}
		}
		return say("ok")
	})
	w.srv.schedules.start()
	sid := w.session(map[string]string{InteractiveKey: "true", "tools": "bash"})
	w.srv.modes.Set(sid, core.PermPlan)
	id := w.schedule(core.ScheduleRequest{EverySeconds: 60, SessionID: sid})
	w.clock.Advance(time.Minute)
	run := *w.get(id).LastRun()
	if run.SessionID != sid || run.Outcome != core.ScheduleRunRunning {
		t.Fatalf("run %+v", run)
	}
	// A prompt sent meanwhile waits for it.
	p := w.mustSubmit(sid, "hello again", interactive)
	eventually(t, "prompt launched", func() bool { return w.srv.executor.Tracked(p) })
	close(block)
	waitTask(t, w.srv, p)
	w.quiet(sid)
	k, err := w.srv.Store.GetTask(context.Background(), run.TaskID)
	if err != nil || k.Metadata["tools"] != "bash" || k.Metadata[InteractiveKey] != "false" {
		t.Fatalf("task %+v %v", k, err)
	}
	if m, _ := w.srv.modes.Get(sid); m != core.PermPlan {
		t.Fatalf("the run changed the session's mode to %s", m)
	}
}

// S63-5
func TestTwoSchedulersOneStore(t *testing.T) { testTwoSchedulers(t, store.NewMemory(), 15) }

func TestTwoSchedulersOnePostgres(t *testing.T) { testTwoSchedulers(t, openPostgres(t), 15) }

func testTwoSchedulers(t *testing.T, st store.Store, slots int) {
	t.Helper()
	a := newHarnessWith(t, okProvider, Options{Store: st})
	b := newHarnessWith(t, okProvider, Options{Store: st})
	id := a.schedule(core.ScheduleRequest{EverySeconds: 3600})
	a.srv.schedules.start()
	b.srv.schedules.start()
	for i := range slots {
		var wg sync.WaitGroup
		for _, w := range []*wakeHarness{a, b} {
			wg.Add(1)
			go func() { defer wg.Done(); w.clock.Advance(time.Hour) }()
		}
		wg.Wait()
		eventually(t, "nothing runs", func() bool { return a.srv.executor.Active()+b.srv.executor.Active() == 0 })
		a.clock.Advance(0)
		b.clock.Advance(0)
		if runs := a.get(id).Runs; len(runs) != i+1 {
			t.Fatalf("slot %d: %d runs", i+1, len(runs))
		}
	}
	sessions, err := st.ListSessions(context.Background(), store.SessionFilter{})
	if err != nil || len(sessions) != slots {
		t.Fatalf("%d sessions for %d slots, %v", len(sessions), slots, err)
	}
}

// S63-6
func TestMissedSlotsCollapse(t *testing.T) {
	var prompt atomic.Value
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		prompt.Store(lastMessage(req))
		return say("ok")
	})
	id := w.schedule(core.ScheduleRequest{EverySeconds: 3600})
	at := w.schedule(core.ScheduleRequest{At: w.clock.Now().Add(time.Hour).Format(time.RFC3339), Prompt: "once"})
	w.clock.Advance(10*time.Hour + 10*time.Minute) // the daemon is down
	w.srv.schedules.start()
	w.clock.Advance(0)
	run := w.settled(id)
	s := w.get(id)
	if len(s.Runs) != 1 || run.Missed != 10 || !run.Slot.Equal(s.CreatedAt.Add(10*time.Hour)) || !s.NextAt.Equal(s.CreatedAt.Add(11*time.Hour)) {
		t.Fatalf("runs %+v next %v", s.Runs, s.NextAt)
	}
	once := w.settled(at)
	w.clock.Advance(24 * time.Hour)
	if s := w.get(at); len(s.Runs) != 1 || once.Missed != 1 || s.Status != core.ScheduleEnded || s.StatusReason != "ran once" {
		t.Fatalf("a missed at: %+v", s)
	}
}

func TestLateRunSaysSo(t *testing.T) {
	var prompt atomic.Value
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		prompt.Store(lastMessage(req))
		return say("ok")
	})
	id := w.schedule(core.ScheduleRequest{Daily: "09:00"})
	w.clock.Advance(5*time.Hour + 40*time.Minute)
	w.srv.schedules.start()
	w.clock.Advance(0)
	w.settled(id)
	if want := "This scheduled prompt was due 2026-03-02 09:00 and started 2026-03-02 13:40.\n\ncheck the deps"; prompt.Load() != want {
		t.Fatalf("prompt %q", prompt.Load())
	}
}

// crashed builds the state a killed daemon leaves: a claimed run saved to
// disk, and whatever edit adds.
func crashed(t *testing.T, edit func(m *store.Memory, s *core.Schedule)) (state, id string) {
	t.Helper()
	dir := t.TempDir()
	state = filepath.Join(dir, "state.json")
	m, err := store.OpenMemoryFileWithSessionLogs(state, filepath.Join(dir, "sessions"), store.DefaultDeltaBytes)
	if err != nil {
		t.Fatal(err)
	}
	now := newFakeClock().Now()
	s, err := core.NewSchedule(core.ScheduleRequest{Prompt: "check the deps", EverySeconds: 3600, ProjectDir: t.TempDir()}, now.Add(-time.Hour), time.Local)
	if err != nil {
		t.Fatal(err)
	}
	next := now.Add(time.Hour)
	s.MachineID, s.NextAt = "machine-test", &next
	s.AddRun(core.ScheduleRun{Slot: now, SessionID: "ses_chosen", TaskID: "tsk_chosen", Outcome: core.ScheduleRunClaimed})
	if edit != nil {
		edit(m, s)
	}
	if err := m.CreateSchedule(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	return state, s.ID
}

// S63-7
func TestCrashAfterClaimStartsOnce(t *testing.T) {
	state, id := crashed(t, nil)
	w := newHarnessWith(t, okProvider, Options{StatePath: state})
	w.srv.schedules.start()
	w.clock.Advance(0)
	run := w.settled(id)
	if run.TaskID != "tsk_chosen" || run.SessionID != "ses_chosen" || run.Outcome != core.ScheduleRunCompleted || len(w.get(id).Runs) != 1 {
		t.Fatalf("runs %+v", w.get(id).Runs)
	}
	w.clock.Advance(59 * time.Minute)
	if n := len(w.tasks("ses_chosen")); n != 1 {
		t.Fatalf("%d tasks for one claim", n)
	}
}

// S63-8
func TestCrashedRunIsNotRestarted(t *testing.T) {
	ctx := context.Background()
	for name, edit := range map[string]func(m *store.Memory, s *core.Schedule){
		"events but no task": func(m *store.Memory, _ *core.Schedule) {
			if err := m.AppendEvent(ctx, &core.Event{ID: "evt_1", TaskID: "tsk_chosen", SessionID: "ses_chosen", Type: "tool.start", At: core.Now()}); err != nil {
				t.Fatal(err)
			}
		},
		"a task that did not finish": func(m *store.Memory, s *core.Schedule) {
			s.Runs[0].Outcome = core.ScheduleRunRunning
			if err := m.CreateTask(ctx, &core.Task{ID: "tsk_chosen", SessionID: "ses_chosen", State: core.TaskRunning, Version: 1, CreatedAt: core.Now()}); err != nil {
				t.Fatal(err)
			}
		},
		"started, and every trace is lost": func(_ *store.Memory, s *core.Schedule) { s.Runs[0].Outcome = core.ScheduleRunRunning },
	} {
		t.Run(name, func(t *testing.T) {
			state, id := crashed(t, edit)
			var calls atomic.Int32
			w := newHarnessWith(t, func(context.Context, model.Request) (*model.Response, error) { calls.Add(1); return say("ok") }, Options{StatePath: state})
			w.srv.schedules.start()
			w.clock.Advance(0)
			if run := w.get(id).LastRun(); run.Outcome != core.ScheduleRunInterrupted || calls.Load() != 0 || w.srv.executor.Active() != 0 {
				t.Fatalf("run %+v, %d calls", run, calls.Load())
			}
			// The next slot still runs.
			w.clock.Advance(time.Hour)
			w.settled(id)
			if runs := w.get(id).Runs; len(runs) != 2 || runs[1].Outcome != core.ScheduleRunCompleted {
				t.Fatalf("runs %+v", runs)
			}
		})
	}
}

// The claim is on disk before the run starts, or the run does not start.
func TestClaimIsSavedFirst(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	var w *wakeHarness
	var onDisk atomic.Bool
	w = newHarnessWith(t, func(context.Context, model.Request) (*model.Response, error) {
		b, _ := os.ReadFile(state)
		onDisk.Store(strings.Contains(string(b), `"slot"`))
		return say("ok")
	}, Options{StatePath: state})
	w.srv.schedules.start()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 60})
	w.clock.Advance(time.Minute)
	if w.settled(id); !onDisk.Load() {
		t.Fatal("the run started before its claim was saved")
	}
}

// S63-9
func TestScheduleDefers(t *testing.T) {
	block := make(chan struct{})
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if strings.HasSuffix(lastMessage(req), "slow") {
			select {
			case <-block:
			case <-ctx.Done():
			}
		}
		return say("ok")
	})
	var draining atomic.Bool
	w.srv.API.SetDaemonControl(&api.DaemonControl{Draining: draining.Load})
	w.srv.schedules.start()

	// The previous run is still going.
	id := w.schedule(core.ScheduleRequest{EverySeconds: 3600, Prompt: "slow"})
	w.clock.Advance(4*time.Hour + 30*time.Minute)
	if runs := w.get(id).Runs; len(runs) != 1 || runs[0].Outcome != core.ScheduleRunRunning {
		t.Fatalf("runs %+v", runs)
	}
	if _, err := w.srv.schedules.RunNow(context.Background(), id); err == nil {
		t.Fatal("a second run beside the first")
	}
	// The session is busy.
	sid := w.session(interactive)
	busy := w.schedule(core.ScheduleRequest{EverySeconds: 3600, SessionID: sid})
	w.mustSubmit(sid, "slow", interactive)
	w.clock.Advance(2*time.Hour + 30*time.Minute)
	if s := w.get(busy); len(s.Runs) != 0 || !s.NextAt.Equal(s.CreatedAt.Add(time.Hour)) {
		t.Fatalf("a busy session's slot must stay due: %+v", s)
	}
	close(block)
	w.quiet(sid)
	eventually(t, "first run over", func() bool { return w.srv.executor.Active() == 0 })
	// A handover drains.
	draining.Store(true)
	w.clock.Advance(time.Minute)
	if len(w.get(busy).Runs) != 0 || len(w.get(id).Runs) != 1 {
		t.Fatal("a run started during a handover")
	}
	draining.Store(false)
	w.clock.Advance(schedulePoll)
	w.settled(busy)
	w.settled(id)
	if runs := w.get(busy).Runs; len(runs) != 1 || runs[0].Missed != 2 {
		t.Fatalf("busy: %+v", runs)
	}
	if runs := w.get(id).Runs; len(runs) != 2 || runs[1].Missed != 6 {
		t.Fatalf("previous: %+v", runs)
	}
}

// S63-10
func TestScheduleRefusesWhatNeedsAPerson(t *testing.T) {
	var mu sync.Mutex
	var results []string
	step := 0
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		step++
		switch step {
		case 1:
			return toolCall("q", "ask_user_question", map[string]any{"questions": []any{map[string]any{"question": "Which?", "header": "Pick", "options": []any{
				map[string]any{"label": "A", "description": "a"}, map[string]any{"label": "B", "description": "b"}}}}}), nil
		case 2:
			results = append(results, lastMessage(req))
			return bashCall("b", "touch made-by-schedule", nil), nil
		case 3:
			results = append(results, lastMessage(req))
		}
		return say("done without")
	})
	w.srv.schedules.start()
	dir := t.TempDir()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 60, ProjectDir: dir, PermissionMode: "manual"})
	w.clock.Advance(time.Minute)
	run := w.settled(id)
	mu.Lock()
	defer mu.Unlock()
	if run.Outcome != core.ScheduleRunCompleted || len(results) != 2 || fileExists(filepath.Join(dir, "made-by-schedule")) {
		t.Fatalf("run %+v results %q", run, results)
	}
	for _, r := range results {
		if !strings.Contains(strings.ToLower(r), "error") {
			t.Errorf("not refused: %s", r)
		}
	}
}

func TestScheduleDefaultModeIsNeverBypass(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	home := os.Getenv("ONLYBASH_HOME")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"defaultMode":"bypassPermissions"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.srv.schedules.start()
	unnamed := w.schedule(core.ScheduleRequest{EverySeconds: 60})
	named := w.schedule(core.ScheduleRequest{EverySeconds: 60, PermissionMode: "bypassPermissions"})
	w.clock.Advance(time.Minute)
	for id, want := range map[string]core.PermissionMode{unnamed: core.PermAuto, named: core.PermBypass} {
		k, err := w.srv.Store.GetTask(context.Background(), w.settled(id).TaskID)
		if err != nil || k.Execution.PermissionMode != want {
			t.Errorf("mode %q, want %q, %v", k.Execution.PermissionMode, want, err)
		}
	}
}

// S63-11
func TestSchedulePauses(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) {
		if fail.Load() {
			return nil, errors.New("no such model")
		}
		return say("ok")
	})
	w.srv.schedules.start()
	ctx := context.Background()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 3600})
	for i := 1; i <= 3; i++ {
		if s := w.get(id); s.Status != core.ScheduleActive {
			t.Fatalf("paused after %d failures", i-1)
		}
		w.clock.Advance(time.Hour)
		if run := w.settled(id); run.Outcome != core.ScheduleRunFailed {
			t.Fatalf("run %+v", run)
		}
	}
	if s := w.get(id); s.Status != core.SchedulePaused || !strings.Contains(s.StatusReason, "3 failures in a row") || !strings.Contains(s.StatusReason, "no such model") {
		t.Fatalf("%s %q", s.Status, s.StatusReason)
	}
	w.clock.Advance(5 * time.Hour)
	if n := len(w.get(id).Runs); n != 3 {
		t.Fatal("a paused schedule ran")
	}
	fail.Store(false)
	if v, err := w.srv.schedules.Resume(ctx, id); err != nil || !v.NextAt.After(w.clock.Now()) || v.Failures != 0 {
		t.Fatalf("resume %+v %v", v, err)
	}
	w.clock.Advance(time.Hour)
	if run := w.settled(id); run.Outcome != core.ScheduleRunCompleted || run.Missed != 0 {
		t.Fatalf("after resume %+v", run)
	}

	dir := filepath.Join(t.TempDir(), "p")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	folder := w.schedule(core.ScheduleRequest{EverySeconds: 60, ProjectDir: dir})
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	sid := w.session(interactive)
	session := w.schedule(core.ScheduleRequest{EverySeconds: 60, SessionID: sid})
	if err := w.srv.Store.DeleteSession(ctx, sid); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(time.Minute)
	for id, want := range map[string]string{folder: "is missing", session: "was deleted"} {
		if s := w.get(id); s.Status != core.SchedulePaused || !strings.Contains(s.StatusReason, want) || len(s.Runs) != 0 {
			t.Errorf("%s: %s %q", want, s.Status, s.StatusReason)
		}
	}
}

func TestScheduleActionsAndLimits(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	w.srv.schedules.start()
	ctx := context.Background()
	dir := t.TempDir()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 3600, ProjectDir: dir})
	next := *w.get(id).NextAt
	if _, err := w.srv.schedules.RunNow(ctx, id); err != nil {
		t.Fatal(err)
	}
	if run := w.settled(id); !run.Manual || !w.get(id).NextAt.Equal(next) {
		t.Fatal("run moved next_at")
	}
	if _, err := w.srv.schedules.Pause(ctx, id); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(3 * time.Hour)
	if n := len(w.get(id).Runs); n != 1 {
		t.Fatalf("%d runs while paused", n)
	}
	if err := w.srv.schedules.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	// It expires after 30 days.
	id = w.schedule(core.ScheduleRequest{Daily: "09:00", ProjectDir: dir})
	w.clock.Advance(40 * 24 * time.Hour)
	eventually(t, "runs over", func() bool { w.clock.Advance(0); return w.srv.executor.Active() == 0 })
	w.clock.Advance(24 * time.Hour)
	if s := w.get(id); s.Status != core.ScheduleEnded || s.StatusReason != "expired" {
		t.Fatalf("%s %q", s.Status, s.StatusReason)
	}
	if _, err := w.srv.schedules.Resume(ctx, id); err == nil {
		t.Fatal("an ended schedule resumed")
	}
	// S63-2: the 51st. Ended ones do not count.
	for range core.MaxSchedules {
		w.schedule(core.ScheduleRequest{EverySeconds: 3600, ProjectDir: dir})
	}
	if _, err := w.srv.schedules.Create(ctx, core.ScheduleRequest{Prompt: "x", EverySeconds: 3600, ProjectDir: dir}, false); !errors.Is(err, core.ErrInvalidSchedule) {
		t.Fatalf("the 51st: %v", err)
	}
}

func TestStopInterruptsRun(t *testing.T) {
	st := store.NewMemory()
	w := newHarnessWith(t, func(ctx context.Context, _ model.Request) (*model.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, Options{Store: st})
	w.srv.schedules.start()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 60})
	w.clock.Advance(time.Minute)
	if err := w.srv.Close(); err != nil {
		t.Fatal(err)
	}
	if run := w.get(id).LastRun(); run.Outcome != core.ScheduleRunInterrupted {
		t.Fatalf("run %+v", run)
	}
}

// timerHook is the clock under test, telling when a timer is set.
type timerHook struct {
	clock
	set func()
}

func (c timerHook) AfterFunc(d time.Duration, f func()) func() {
	c.set()
	return c.clock.AfterFunc(d, f)
}

// A run is over for others only once the scheduler is due to look at it. In
// between, a test that waited for the run moved the clock past that look.
func TestRunEndsWithSchedulerTold(t *testing.T) {
	block := make(chan struct{})
	w := newWakeHarness(t, func(ctx context.Context, _ model.Request) (*model.Response, error) {
		select {
		case <-block:
		case <-ctx.Done():
		}
		return say("ok")
	})
	var ending, told, early atomic.Bool
	w.srv.schedules.clock = timerHook{w.clock, func() {
		if !ending.Load() {
			return
		}
		// Nobody can ask about the run while its end holds the lock.
		if e := w.srv.executor; e.mu.TryLock() {
			early.Store(len(e.inflight) == 0)
			e.mu.Unlock()
		}
		told.Store(true)
	}}
	w.srv.schedules.start()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 3600})
	w.clock.Advance(time.Hour)
	ending.Store(true)
	close(block)
	eventually(t, "scheduler told", told.Load)
	if early.Load() {
		t.Fatal("the run counted as over before the scheduler was told")
	}
	if run := w.settled(id); run.Outcome != core.ScheduleRunCompleted {
		t.Fatalf("run %+v", run)
	}
}
