package workflow_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
)

// awayHost's provider fails with why until it is back.
type awayHost struct {
	*host
	mu    sync.Mutex
	why   string
	until time.Time
}

func (h *awayHost) set(why string) { h.mu.Lock(); h.why = why; h.mu.Unlock() }
func (h *awayHost) Failure(context.Context, string) (string, time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.why, h.until
}

type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

func newAway(t *testing.T, why string, st store.WorkflowStore) (*awayHost, *workflow.Driver, *clock) {
	t.Helper()
	h := &awayHost{why: why}
	h.host = newHost(func(int, workflow.PhaseSpec, string) core.TaskState {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.why != "" {
			return core.TaskFailed
		}
		return core.TaskCompleted
	})
	c := &clock{at: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	d := workflow.NewDriver(h, workflow.Options{Clock: c.now, PollEvery: time.Hour, Store: st, Owner: "one", RenewEvery: -1})
	h.d = d
	t.Cleanup(func() { d.Close() })
	return h, d, c
}

func (h *awayHost) turns() int { h.host.mu.Lock(); defer h.host.mu.Unlock(); return len(h.specs) }

// waitTurns waits until the run has had n phase turns and is in state want.
func (h *awayHost) waitTurns(t *testing.T, id string, n int, want core.WorkflowRunState) *core.WorkflowRun {
	t.Helper()
	for range 1000 {
		if r, err := h.d.Get(id); err == nil && h.turns() >= n && r.State == want && r.PhaseTaskID == "" {
			return r
		}
		time.Sleep(5 * time.Millisecond)
	}
	r, _ := h.d.Get(id)
	t.Fatalf("%d turns, run %+v; want %d turns, %s", h.turns(), r, n, want)
	return nil
}

// While the provider is away no attempt is used up, and the run goes on by
// itself, also when the daemon was started again meanwhile.
func TestRunWaitsForTheProviderAndGoesOn(t *testing.T) {
	st := store.NewMemory()
	h, d, c := newAway(t, model.ConnectionFailed, st)
	run, err := d.Start(context.Background(), "ses_1", goalflow.Name, "work", workflow.StartOptions{Goals: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	wait := time.Minute
	for n := 1; n <= 8; n++ {
		r := h.waitTurns(t, run.ID, n, core.WorkflowPaused)
		if r.PauseReason != "provider_away" || r.ResumeAt == nil || r.ResumeAt.Sub(c.now()) != wait || r.Attempt != 1 || r.Waits != n {
			t.Fatalf("wait %d: %+v", n, r)
		}
		if d.Waiting() != 1 {
			t.Fatal("the daemon does not know that a run waits")
		}
		c.add(wait)
		workflow.Look(d)
		wait = min(2*wait, 30*time.Minute)
	}
	r := h.waitTurns(t, run.ID, 9, core.WorkflowPaused)
	d.Shutdown()
	d.Close()

	h2, d2, c2 := newAway(t, "", st)
	c2.add(r.ResumeAt.Sub(c2.now()) - time.Second)
	if n, err := d2.Recover(context.Background()); n != 1 || err != nil {
		t.Fatalf("took %d %v", n, err)
	}
	time.Sleep(50 * time.Millisecond)
	if h2.turns() != 0 {
		t.Fatal("it did not wait after the restart")
	}
	c2.add(time.Second)
	workflow.Look(d2)
	for range 1000 {
		if h2.turns() > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("it did not go on after the restart")
}

func TestRunWaitsForTheEndOfALimit(t *testing.T) {
	h, d, c := newAway(t, "rate_limit", nil)
	h.until = c.now().Add(5 * time.Hour)
	run, _ := d.Start(context.Background(), "ses_1", goalflow.Name, "work", workflow.StartOptions{Goals: []string{"a"}})
	r := h.waitTurns(t, run.ID, 1, core.WorkflowPaused)
	if r.PauseReason != "rate_limited" || r.ResumeAt == nil || r.ResumeAt.Sub(h.until) != 2*time.Second {
		t.Fatalf("%+v", r)
	}
	// The person's pause ends the wait.
	if r, err := d.Pause(context.Background(), run.ID, ""); err != nil || r.ResumeAt != nil || r.PauseReason != "person" {
		t.Fatalf("%+v %v", r, err)
	}
	c.add(24 * time.Hour)
	workflow.Look(d)
	time.Sleep(50 * time.Millisecond)
	if h.turns() != 1 || d.Waiting() != 0 {
		t.Fatal("it went on after the person paused it")
	}
}

func TestRunThatOnlyAPersonCanMend(t *testing.T) {
	h, d, _ := newAway(t, "authentication_failed", nil)
	run, _ := d.Start(context.Background(), "ses_1", goalflow.Name, "work", workflow.StartOptions{Goals: []string{"a"}})
	r := h.waitTurns(t, run.ID, 1, core.WorkflowPaused)
	if r.PauseReason != "provider_refused" || r.ResumeAt != nil || r.Attempt != 1 {
		t.Fatalf("%+v", r)
	}
	h.set("")
	if _, err := d.Resume(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; h.turns() < 2; i++ {
		if i > 2000 {
			t.Fatal("it did not go on")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The client of a headless run leaves when it pauses.
func TestHeadlessRunDoesNotGoOnUnseen(t *testing.T) {
	h, d, _ := newAway(t, "server_error", nil)
	run, _ := d.Start(context.Background(), "ses_1", goalflow.Name, "work", workflow.StartOptions{Goals: []string{"a"},
		Settings: map[string]string{workflow.SettingNoWait: "true"}})
	if r := h.waitTurns(t, run.ID, 1, core.WorkflowPaused); r.ResumeAt != nil {
		t.Fatalf("%+v", r)
	}
}

// askHost never gets an answer before its context ends.
type askHost struct {
	*awayHost
	questions chan string
}

func (h *askHost) Ask(ctx context.Context, _, _ string, q core.Question) (string, error) {
	h.questions <- q.Question
	<-ctx.Done()
	return "", nil
}

// A question that waits when the daemon stops is asked again by the next one.
// Before, the phase was tried once more, over its limit and paid.
func TestQuestionIsAskedAgainAfterARestart(t *testing.T) {
	st := store.NewMemory()
	start := func(owner string) (*askHost, *workflow.Driver) {
		h := &askHost{awayHost: &awayHost{}, questions: make(chan string, 4)}
		h.host = newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return core.TaskCompleted })
		d := workflow.NewDriver(h, workflow.Options{PollEvery: time.Hour, Store: st, Owner: owner, RenewEvery: -1})
		h.d = d
		t.Cleanup(func() { d.Close() })
		return h, d
	}
	question := func(h *askHost) string {
		select {
		case q := <-h.questions:
			return q
		case <-time.After(10 * time.Second):
			t.Fatal("no question")
			return ""
		}
	}
	h, d := start("one")
	if _, err := d.Start(context.Background(), "ses_1", goalflow.Name, "work", workflow.StartOptions{Goals: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	first := question(h)
	d.Shutdown()
	d.Close()
	h2, d2 := start("two")
	if n, err := d2.Recover(context.Background()); n != 1 || err != nil {
		t.Fatalf("took %d %v", n, err)
	}
	if again := question(h2); again != first || h2.turns() != 0 {
		t.Fatalf("%q after %d more turns, was %q", again, h2.turns(), first)
	}
}
