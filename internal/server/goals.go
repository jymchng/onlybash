package server

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// goalKeeper drives the /goal of a session that goes on without a terminal
// (card #544): a terminal that leaves one hands it over, and from then on its
// Driver is core.GoalKept until somebody clears or replaces it. So there is one
// driver at any time. The check itself happens at the end of each turn, within
// the run (runtime.KeptGoal). What is left for here is a session that is idle:
// at the handover, after a failure of the provider, and when the daemon starts.
type goalKeeper struct {
	srv   *Server
	clock clock

	mu     sync.Mutex
	next   map[string]goalTry
	fails  map[string]int    // tries in a row that the provider failed, by session
	broke  map[string]string // the kind of failure that ended a turn, by task
	kept   map[string]bool   // sessions with a goal to drive, so that the turns of others ask the store nothing
	busy   int
	closed bool
	work   sync.WaitGroup
}

// goalTry is a look at an idle session that waits for its time.
type goalTry struct{ stop func() }

// goalWaits are the waits after a failure of the provider; then the goal
// pauses. They are those of a terminal (internal/tui/goal_retry.go).
var goalWaits = []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute}

const (
	// goalClaim is how long a check of another server is believed to go on.
	goalClaim = 3 * time.Minute
	// goalSettle lets the prompt arrive that /goal sends after the goal itself.
	goalSettle   = 2 * time.Second
	goalCutShort = "The provider failed and cut the last turn short."
	// wakeGoal marks a turn that goes on with the goal.
	wakeGoal = "goal"
)

func newGoalKeeper(s *Server, c clock) *goalKeeper {
	if c == nil {
		c = realClock{}
	}
	return &goalKeeper{srv: s, clock: c, next: map[string]goalTry{}, fails: map[string]int{}, broke: map[string]string{}, kept: map[string]bool{}}
}

// start goes on with the goals that the daemon before this one drove.
func (k *goalKeeper) start() {
	list, err := k.srv.Store.ListSessions(context.Background(), store.SessionFilter{})
	if err != nil {
		slog.Warn("goals: list the sessions", "err", err)
		return
	}
	for _, s := range list {
		if s.Goal == nil || s.Goal.Driver != core.GoalKept || s.Remote != nil || s.MachineID != k.srv.Config.MachineID {
			continue
		}
		k.keep(s.ID, true)
		if s.Goal.Status != core.GoalPaused {
			k.after(s.ID, 0, false)
		}
	}
}

func (k *goalKeeper) close() {
	if k == nil {
		return
	}
	k.mu.Lock()
	k.closed = true
	for id, t := range k.next {
		t.stop()
		delete(k.next, id)
	}
	k.mu.Unlock()
	k.work.Wait()
}

// pending counts what is about to start, which keeps the daemon up.
func (k *goalKeeper) pending() int {
	if k == nil {
		return 0
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.next) + k.busy
}

// after looks at the session once d has passed. cut: its last turn was cut
// short, so the next one starts without a check.
func (k *goalKeeper) after(sessionID string, d time.Duration, cut bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.closed {
		return
	}
	if t, ok := k.next[sessionID]; ok {
		t.stop()
	}
	k.next[sessionID] = goalTry{stop: k.clock.AfterFunc(d, func() {
		k.mu.Lock()
		if _, ok := k.next[sessionID]; !ok || k.closed {
			k.mu.Unlock()
			return
		}
		delete(k.next, sessionID)
		k.busy++
		k.work.Add(1)
		k.mu.Unlock()
		defer func() {
			k.mu.Lock()
			k.busy--
			k.mu.Unlock()
			k.work.Done()
		}()
		k.goOn(sessionID, cut)
	})}
}

// waits reports whether the next try after a failure is due later.
func (k *goalKeeper) waits(sessionID string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	_, ok := k.next[sessionID]
	return ok && k.fails[sessionID] > 0
}

// keep notes whether the session has a goal to drive.
func (k *goalKeeper) keep(sessionID string, yes bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if yes {
		k.kept[sessionID] = true
	} else {
		delete(k.kept, sessionID)
	}
}

func (k *goalKeeper) has(sessionID string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.kept[sessionID]
}

func (k *goalKeeper) handedOver(sessionID string) {
	k.keep(sessionID, true)
	k.told(sessionID)
	k.after(sessionID, goalSettle, false)
}

// change stores what f makes of the goal, if this server drives it. f returns
// false to leave it. It returns the goal as it then is, nil when there is none
// that this server drives.
func (k *goalKeeper) change(ctx context.Context, sessionID string, f func(*core.Session) bool) *core.SessionGoal {
	ctx = context.WithoutCancel(ctx)
	for attempt := 0; ; attempt++ {
		s, err := k.srv.Store.GetSession(ctx, sessionID)
		if err != nil {
			return nil
		}
		ours := s.Goal != nil && s.Goal.Driver == core.GoalKept
		k.keep(sessionID, ours)
		if !ours {
			return nil
		}
		g := *s.Goal
		s.Goal = &g
		if !f(s) {
			return &g
		}
		if s.Goal != nil {
			s.Goal.UpdatedAt = k.clock.Now().UTC()
		}
		err = k.srv.Store.UpdateSession(ctx, s, s.Version)
		if err == nil {
			k.told(sessionID)
			return s.Goal
		}
		if !errors.Is(err, store.ErrConflict) || attempt >= 10 {
			slog.Warn("goals: store", "session_id", sessionID, "err", err)
			return nil
		}
	}
}

func (k *goalKeeper) told(sessionID string) {
	if e := k.srv.executor; e != nil && e.onChange != nil {
		e.onChange(api.Notification{Type: "session.changed", SessionID: sessionID})
	}
}

func (k *goalKeeper) pause(ctx context.Context, sessionID string) {
	k.change(ctx, sessionID, func(s *core.Session) bool {
		was := s.Goal.Status
		s.Goal.Status = core.GoalPaused
		return was != core.GoalPaused
	})
	k.forget(sessionID)
}

func (k *goalKeeper) forget(sessionID string) {
	k.mu.Lock()
	delete(k.fails, sessionID)
	k.mu.Unlock()
}

// personWrote takes up a paused goal, as a message in a terminal does.
func (k *goalKeeper) personWrote(sessionID string) {
	k.forget(sessionID)
	k.change(context.Background(), sessionID, func(s *core.Session) bool {
		was := s.Goal.Status
		s.Goal.Status = core.GoalActive
		return was == core.GoalPaused
	})
}

// active is the goal to work on now, nil for none. One of a session that is
// neither in the background nor on a screen pauses: nothing may cost money
// unseen.
func (k *goalKeeper) active(ctx context.Context, sessionID string) *core.SessionGoal {
	g := k.change(ctx, sessionID, func(*core.Session) bool { return false })
	if g == nil || g.Status == core.GoalPaused {
		return nil
	}
	if !k.srv.seen(ctx, sessionID) {
		k.pause(ctx, sessionID)
		return nil
	}
	return g
}

// failed waits for the provider, or pauses the goal when that is no use.
func (k *goalKeeper) failed(ctx context.Context, sessionID, failure string, cut bool) {
	k.mu.Lock()
	n := k.fails[sessionID]
	k.fails[sessionID]++
	k.mu.Unlock()
	if !model.Passes(failure) || n >= len(goalWaits) {
		k.pause(ctx, sessionID)
		return
	}
	k.after(sessionID, goalWaits[n], cut)
}

// turnEnded sees to what comes after a turn of the session.
func (k *goalKeeper) turnEnded(sessionID, taskID string) {
	if k == nil {
		return
	}
	k.mu.Lock()
	failure := k.broke[taskID]
	delete(k.broke, taskID)
	closed := k.closed
	k.mu.Unlock()
	if closed || !k.has(sessionID) || k.srv.executor.stopping() {
		return // the next daemon goes on
	}
	ctx := context.Background()
	if k.active(ctx, sessionID) == nil {
		return
	}
	task, err := k.srv.Store.GetTask(ctx, taskID)
	if err != nil {
		return
	}
	switch task.State {
	case core.TaskCancelled:
		k.pause(ctx, sessionID)
	case core.TaskFailed:
		k.failed(ctx, sessionID, failure, true)
	case core.TaskCompleted:
		if !k.waits(sessionID) { // the check within the turn may have failed
			k.after(sessionID, 0, false)
		}
	}
}

// goOn checks the goal of an idle session and starts the next turn. While a
// turn runs, or agents of an earlier one, their end leads back to the goal.
func (k *goalKeeper) goOn(sessionID string, cut bool) {
	ctx := context.Background()
	srv := k.srv
	g := k.active(ctx, sessionID)
	if g == nil || srv.API.Draining() || srv.shells.RunningAgents(sessionID) > 0 {
		return
	}
	tasks, idle, err := srv.turns.idle(ctx, sessionID)
	if err != nil {
		k.after(sessionID, wakeSpacing, cut)
		return
	}
	if !idle { // its end leads here, unless another server runs it
		k.after(sessionID, goalClaim, cut)
		return
	}
	// Like the person's last turn at a terminal: one of onlybash -p had flags
	// of its own.
	last := clientTask(slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool { return t.Metadata[InteractiveKey] != "true" }))
	if last == nil {
		k.pause(ctx, sessionID) // nobody has said yet how turns run here
		return
	}
	reason := goalCutShort
	if !cut {
		now, mine := k.clock.Now(), false
		if g = k.change(ctx, sessionID, func(s *core.Session) bool {
			mine = s.Goal.Status == core.GoalActive || s.Goal.Status == core.GoalChecking && now.Sub(s.Goal.UpdatedAt) >= goalClaim
			if mine {
				s.Goal.Status = core.GoalChecking
			}
			return mine
		}); g == nil || g.Status == core.GoalPaused {
			return
		}
		if !mine { // a server that stopped in the middle, or one that still works
			k.after(sessionID, goalClaim-now.Sub(g.UpdatedAt), cut)
			return
		}
		cctx, done := context.WithTimeout(ctx, 2*time.Minute)
		asked := g.Condition + "\n(Spent on it so far: " + now.Sub(g.SetAt).Round(time.Second).String() + ")"
		res, err := srv.executor.CheckGoal(cctx, sessionID, asked)
		done()
		k.checked(ctx, sessionID, g, res, false, err)
		if err == nil && (res.Met || res.Impossible) && srv.executor.onChange != nil {
			srv.executor.onChange(api.Notification{Type: "goal.checked", SessionID: sessionID, Goal: &api.GoalEnd{Goal: g.Condition, Met: res.Met,
				Limit: res.Limit, Impossible: res.Impossible, Reason: res.Reason, Turns: g.Turns + 1, ElapsedMS: k.clock.Now().Sub(g.SetAt).Milliseconds()}})
		}
		if err != nil || res.Met || res.Impossible {
			return
		}
		reason = res.Reason
	}
	if err := k.startTurn(ctx, sessionID, last, g.Condition, reason); err != nil && !errors.Is(err, errSessionBusy) {
		slog.Warn("goals: start the next turn", "session_id", sessionID, "err", err)
		k.pause(ctx, sessionID)
	}
}

// startTurn starts a turn like the person's last one, in the session's mode.
func (k *goalKeeper) startTurn(ctx context.Context, sessionID string, last *core.Task, goal, reason string) error {
	srv := k.srv
	task, err := wakeTask(last, wakeGoal)
	if err != nil {
		return err
	}
	task.Input = core.GoalTurn(goal, reason)
	if !srv.executor.hasMode(sessionID) {
		task.Execution.PermissionMode = last.Execution.PermissionMode
	}
	if err := srv.turns.create(ctx, task, func() error {
		if _, idle, err := srv.turns.idle(ctx, sessionID); err != nil {
			return err
		} else if g := k.active(ctx, sessionID); !idle || g == nil || g.Condition != goal {
			return errSessionBusy
		}
		return nil
	}); err != nil {
		return err
	}
	if srv.executor.onChange != nil {
		srv.executor.onChange(api.Notification{Type: "task.changed", TaskID: task.ID, SessionID: sessionID, AgentID: task.AgentID, State: string(task.State)})
	}
	if err := srv.executor.start(ctx, task); err != nil {
		srv.turns.ended(sessionID, task.ID)
		return errs.Errorf("start %s: %w", task.ID, err)
	}
	return nil
}

// checked stores what came of a check of g, if that is still the goal.
func (k *goalKeeper) checked(ctx context.Context, sessionID string, g *core.SessionGoal, res *runtime.GoalCheck, idle bool, err error) {
	k.change(ctx, sessionID, func(s *core.Session) bool {
		if s.Goal.Condition != g.Condition || !s.Goal.SetAt.Equal(g.SetAt) {
			return false
		}
		if s.Goal.Status == core.GoalChecking {
			s.Goal.Status = core.GoalActive
		}
		switch {
		case err != nil:
			return true
		case res.Met || res.Impossible:
			s.Goal = nil
			return true
		case idle:
			s.Goal.Status = core.GoalPaused
		}
		s.Goal.Turns++
		s.Goal.Tokens += res.Tokens
		return true
	})
	if err != nil {
		k.failed(ctx, sessionID, checkFailure(err), false)
		return
	}
	k.forget(sessionID)
}

// checkFailure is the kind of failure of a check that got no answer.
func checkFailure(err error) string {
	var refused interface{ ErrorCode() string }
	if errors.As(err, &refused) && refused.ErrorCode() == core.CodeProviderAway {
		return "server_error"
	}
	return model.Failure(err)
}

// keptGoal is runtime.KeptGoal for one turn.
type keptGoal struct {
	k             *goalKeeper
	session, task string
}

// of is the goal of a turn that a person may answer; the others end by
// themselves. A turn that a person wrote takes up a paused goal, as in a
// terminal; one of a program, a message or another conversation does not.
func (k *goalKeeper) of(task *core.Task, sess *core.Session) runtime.KeptGoal {
	if k == nil || task.ParentTaskID != "" || task.Metadata[core.MetaWorkflowRunID] != "" {
		return nil
	}
	if sess.Goal != nil && sess.Goal.Driver == core.GoalKept {
		k.keep(sess.ID, true)
		if typedByPerson(task) {
			k.personWrote(sess.ID)
		}
	}
	if task.Metadata[InteractiveKey] != "true" {
		return nil
	}
	return keptGoal{k, sess.ID, task.ID}
}

func (g keptGoal) Now(ctx context.Context) *core.SessionGoal {
	if !g.k.has(g.session) {
		return nil
	}
	return g.k.active(ctx, g.session)
}

func (g keptGoal) Checked(ctx context.Context, was *core.SessionGoal, res *runtime.GoalCheck, idle bool, err error) {
	g.k.checked(ctx, g.session, was, res, idle, err)
}

func (g keptGoal) Broke(failure string) {
	if failure == "" {
		return
	}
	g.k.mu.Lock()
	g.k.broke[g.task] = failure
	g.k.mu.Unlock()
}
