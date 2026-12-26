//go:build unix

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

const day = 24 * time.Hour

// cleaner is a server whose setting is 7 days, whose clock has been watched
// for long enough, with one conversation that is 30 days old.
type cleaner struct {
	*Server
	t    *testing.T
	home string
	now  time.Time
}

func newCleaner(t *testing.T, st store.Store) *cleaner { return newCleanerWith(t, st, answers(1)) }

func newCleanerWith(t *testing.T, st store.Store, p model.Provider) *cleaner {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(home)
	srv, err := New(context.Background(), &config.Config{
		APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: home, Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1",
	}, Options{Version: "test", Provider: p, Store: st, Logger: discardLogger()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	c := &cleaner{Server: srv, t: t, home: home, now: time.Now().UTC().Truncate(time.Second)}
	c.setting(`{"cleanupPeriodDays": 7}`)
	c.watched(cleanupClock{Days: 7, Seen: c.now.Add(-time.Hour), To: c.now.Add(-3 * day)})
	c.session("ses_old", 30*day, nil)
	return c
}

func (c *cleaner) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *cleaner) setting(text string) {
	c.t.Helper()
	c.must(os.WriteFile(config.SettingsPath(), []byte(text), 0o600))
}

func (c *cleaner) watched(k cleanupClock) {
	c.t.Helper()
	b, _ := json.Marshal(k)
	c.must(os.WriteFile(filepath.Join(c.home, "cleanup.json"), b, 0o600))
}

func (c *cleaner) folder(id string) string { return filepath.Join(c.home, "sessions", id) }

// session makes a conversation with one finished turn, last used age ago.
func (c *cleaner) session(id string, age time.Duration, edit func(*core.Session, *core.Task)) {
	c.t.Helper()
	at := c.now.Add(-age)
	s := &core.Session{ID: id, AgentID: "agt_test", MachineID: "machine-test", Status: core.SessionOffline, Version: 1, CreatedAt: at, UpdatedAt: at}
	k := &core.Task{ID: "tsk_" + id, AgentID: "agt_test", SessionID: id, State: core.TaskCompleted, Input: "what " + id + " asked", Version: 1, CreatedAt: at, FinishedAt: &at}
	if edit != nil {
		edit(s, k)
	}
	ctx := context.Background()
	c.must(c.Store.CreateSession(ctx, s))
	c.must(c.Store.CreateTask(ctx, k))
	c.must(c.Store.AppendEvent(ctx, &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: k.ID, SessionID: id, Type: "task.completed", At: at}))
	c.must(c.Store.PutArtifact(ctx, &core.Artifact{ID: "art_" + id, TaskID: k.ID, CreatedAt: at}))
	for _, sub := range []string{"memory", "workspace"} {
		c.must(os.MkdirAll(filepath.Join(c.folder(id), sub), 0o755))
	}
	transcript := filepath.Join(c.folder(id), "memory", "transcript.json")
	c.must(os.WriteFile(transcript, []byte(`[]`), 0o600))
	c.must(os.Chtimes(transcript, at, at))
	c.must(os.Chtimes(c.folder(id), at, at))
}

func (c *cleaner) has(id string) bool {
	c.t.Helper()
	_, err := c.Store.GetSession(context.Background(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		c.t.Fatal(err)
	}
	if fileExists(c.folder(id)) != (err == nil) {
		c.t.Fatalf("%s: record %v, folder %v", id, err == nil, fileExists(c.folder(id)))
	}
	return err == nil
}

// Without these the tests below would pass on a server that never deletes.
func TestCleanupDeletesOldConversations(t *testing.T) { cleanupDeletes(t, store.NewMemory()) }

func TestCleanupPostgres(t *testing.T) {
	st := openPostgres(t)
	cleanupDeletes(t, st)
	t.Run("another machine's", func(t *testing.T) {
		c := newCleaner(t, openPostgres(t))
		c.session("ses_other", 30*day, func(s *core.Session, _ *core.Task) { s.MachineID = "elsewhere" })
		c.session("ses_nofolder", 30*day, nil) // another person's, whose computer has the same name
		c.must(os.RemoveAll(c.folder("ses_nofolder")))
		if n := c.cleanUp(context.Background(), c.now); n != 1 || c.has("ses_old") || !c.has("ses_other") {
			t.Fatalf("%d deleted", n)
		}
		if _, err := c.Store.GetSession(context.Background(), "ses_nofolder"); err != nil {
			t.Fatal(err)
		}
	})
}

func cleanupDeletes(t *testing.T, st store.Store) {
	c := newCleaner(t, st)
	ctx := context.Background()
	c.session("ses_new", 6*day, nil)
	c.session("ses_edge", 8*day, func(s *core.Session, _ *core.Task) { s.Archived = true }) // no reason to keep it
	c.session("ses_read", 30*day, nil)                                                      // read in a terminal, without a prompt, two days ago
	c.must(os.Chtimes(c.folder("ses_read"), c.now.Add(-2*day), c.now.Add(-2*day)))
	c.session("ses_goon", 30*day, nil) // an old conversation with a new turn
	c.must(c.Store.CreateTask(ctx, &core.Task{ID: "tsk_more", SessionID: "ses_goon", State: core.TaskCompleted, Version: 1, CreatedAt: c.now.Add(-day)}))
	// A subagent goes with its conversation, and never before it.
	c.session("ses_child", 30*day, func(_ *core.Session, k *core.Task) { k.ParentTaskID = "tsk_ses_old" })
	c.session("ses_child2", 30*day, func(_ *core.Session, k *core.Task) { k.ParentTaskID = "tsk_ses_new" })
	line := func(age time.Duration, text string) string {
		return fmt.Sprintf(`{"display":%q,"project":"/p","timestamp":%d}`, text, c.now.Add(-age).UnixMilli())
	}
	odd := "not JSON\n" + `{"display":"no time","project":"/p"}`
	c.must(os.WriteFile(config.HistoryPath(), []byte(line(30*day, "old secret")+"\n"+odd+"\n"+line(day, "new")+"\n"), 0o600))

	plan := c.CleanupPlan(ctx)
	if plan.Days != 7 || len(plan.Sessions) != 2 || plan.Prompts != 1 || plan.Waiting != "" {
		t.Fatalf("%+v", plan)
	}
	if !c.has("ses_old") {
		t.Fatal("listing deleted it")
	}
	if n := c.cleanUp(ctx, c.now); n != 2 {
		t.Errorf("%d deleted, want 2", n)
	}
	for id, want := range map[string]bool{"ses_old": false, "ses_edge": false, "ses_child": false,
		"ses_new": true, "ses_child2": true, "ses_read": true, "ses_goon": true} {
		if c.has(id) != want {
			t.Errorf("%s kept: %v", id, !want)
		}
	}
	if _, err := c.Store.GetTask(ctx, "tsk_ses_old"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("its task: %v", err)
	}
	if ev, _ := c.Store.ListEvents(ctx, "tsk_ses_old", 0, 0); len(ev) > 0 {
		t.Error("its events are left")
	}
	if _, err := c.Store.GetArtifact(ctx, "art_ses_old"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("its artifact: %v", err)
	}
	if b, _ := os.ReadFile(config.HistoryPath()); string(b) != odd+"\n"+line(day, "new")+"\n" {
		t.Errorf("prompt history:\n%s", b)
	}
}

// Whatever is in use, or cannot be told, stays.
func TestCleanupKeeps(t *testing.T) {
	ctx := context.Background()
	schedule := func(c *cleaner, st core.ScheduleStatus) {
		at := c.now.Add(-30 * day)
		c.must(c.Store.CreateSchedule(ctx, &core.Schedule{ID: "sch_1", Name: "n", Prompt: "p", Daily: "09:00", SessionID: "ses_old",
			MachineID: "elsewhere", Status: st, Version: 1, CreatedAt: at, UpdatedAt: at}))
	}
	sess := func(edit func(*core.Session)) func(*cleaner) {
		return func(c *cleaner) {
			s, err := c.Store.GetSession(ctx, "ses_old")
			c.must(err)
			edit(s)
			c.must(c.Store.UpdateSession(ctx, s, s.Version))
		}
	}
	task := func(state core.TaskState) func(*cleaner) {
		return func(c *cleaner) {
			c.must(c.Store.CreateTask(ctx, &core.Task{ID: "tsk_x", SessionID: "ses_old", State: state, Version: 1, CreatedAt: c.now.Add(-30 * day)}))
		}
	}
	setting := func(text string) func(*cleaner) { return func(c *cleaner) { c.setting(text) } }
	watched := func(edit func(*cleaner, *cleanupClock)) func(*cleaner) {
		return func(c *cleaner) {
			k := cleanupClock{Days: 7, Seen: c.now.Add(-time.Hour), To: c.now.Add(-3 * day)}
			edit(c, &k)
			c.watched(k)
		}
	}
	for name, with := range map[string]func(*cleaner){
		"no setting":           setting(`{}`),
		"no settings file":     func(c *cleaner) { c.must(os.Remove(config.SettingsPath())) },
		"zero days":            setting(`{"cleanupPeriodDays": 0}`),
		"negative days":        setting(`{"cleanupPeriodDays": -1}`),
		"days as text":         setting(`{"cleanupPeriodDays": "7"}`),
		"half a day":           setting(`{"cleanupPeriodDays": 0.5}`),
		"null":                 setting(`{"cleanupPeriodDays": null}`),
		"more days than exist": setting(`{"cleanupPeriodDays": 9000000000000000000}`),
		"many days":            setting(`{"cleanupPeriodDays": 99999}`),
		"a damaged file":       setting(`{"cleanupPeriodDays": 7`),
		"an empty file":        setting(``),
		"a misspelled key":     setting(`{"cleanupPeriodDay": 7}`),
		"another key unknown":  setting(`{"cleanupPeriodDays": 7, "nosuchkey": 1}`),
		"a folder's setting": func(c *cleaner) {
			c.setting(`{}`)
			dir := c.t.TempDir()
			c.must(os.Mkdir(filepath.Join(dir, ".onlybash"), 0o755))
			for _, f := range []string{"settings.json", "settings.local.json"} {
				c.must(os.WriteFile(filepath.Join(dir, ".onlybash", f), []byte(`{"cleanupPeriodDays": 7}`), 0o600))
			}
			c.t.Chdir(dir)
		},
		"a file that cannot be read": func(c *cleaner) {
			c.must(os.Remove(config.SettingsPath()))
			c.must(os.Mkdir(config.SettingsPath(), 0o755))
		},

		"the clock was never seen": func(c *cleaner) { c.must(os.Remove(filepath.Join(c.home, "cleanup.json"))) },
		"a damaged clock record":   func(c *cleaner) { c.must(os.WriteFile(filepath.Join(c.home, "cleanup.json"), []byte("{"), 0o600)) },
		"a clock record that cannot be written": func(c *cleaner) {
			c.must(os.Remove(filepath.Join(c.home, "cleanup.json")))
			c.must(os.Mkdir(filepath.Join(c.home, "cleanup.json"), 0o755))
		},
		"other days until now": watched(func(_ *cleaner, k *cleanupClock) { k.Days = 70 }),
		"the clock went back":  watched(func(c *cleaner, k *cleanupClock) { k.Seen = c.now.Add(time.Hour) }),
		"the clock went ahead": watched(func(c *cleaner, k *cleanupClock) { k.Seen, k.To = c.now.Add(-26*day), c.now.Add(-90*day) }),
		"ahead, not long ago":  watched(func(c *cleaner, k *cleanupClock) { k.From, k.To = c.now.Add(-26*day), c.now.Add(-2*time.Hour) }),
		"a date in the future": func(c *cleaner) { c.session("ses_future", -400*day, nil) },
		"a turn in the future": func(c *cleaner) {
			c.must(c.Store.CreateTask(ctx, &core.Task{ID: "tsk_f", SessionID: "ses_old", State: core.TaskCompleted, Version: 1, CreatedAt: c.now.Add(400 * day)}))
		},
		"no date at all": func(c *cleaner) {
			c.must(c.Store.DeleteSession(ctx, "ses_old"))
			c.session("ses_old2", 0, nil)
			c.must(os.RemoveAll(c.folder("ses_old2")))
			c.must(c.Store.DeleteSession(ctx, "ses_old2"))
			c.must(c.Store.CreateSession(ctx, &core.Session{ID: "ses_old", MachineID: "machine-test", Version: 1}))
		},
		"a goal":             sess(func(s *core.Session) { s.Goal = &core.SessionGoal{Condition: "done", Status: core.GoalPaused} }),
		"pinned":             sess(func(s *core.Session) { s.Pinned = true }),
		"on another host":    sess(func(s *core.Session) { s.Remote = &core.RemoteRef{Host: "box", SessionID: "ses_there"} }),
		"an active schedule": func(c *cleaner) { schedule(c, core.ScheduleActive) },
		"a paused schedule":  func(c *cleaner) { schedule(c, core.SchedulePaused) },
		"a turn runs":        task(core.TaskRunning),
		"a turn not started": task(core.TaskCreated),
		"a question waits":   task(core.TaskWaitingApproval),
		"a subagent runs": func(c *cleaner) {
			c.session("ses_kid", 30*day, func(_ *core.Session, k *core.Task) { k.ParentTaskID, k.State = "tsk_ses_old", core.TaskRunning })
		},
		"a workflow is paused": func(c *cleaner) {
			c.must(c.Store.CreateWorkflowRun(ctx, &core.WorkflowRun{ID: "wfr_1", SessionID: "ses_old", Workflow: "goal-max", State: core.WorkflowPaused, Version: 1, CreatedAt: c.now.Add(-30 * day)}))
		},
		"a background agent": func(c *cleaner) { c.shells.AgentStarted("ses_old") },
		"a transcript that cannot be read": func(c *cleaner) {
			p := filepath.Join(c.folder("ses_old"), "memory", "transcript.json")
			c.must(os.WriteFile(p, []byte(`[{"role":`), 0o600))
			c.must(os.Chtimes(p, c.now.Add(-30*day), c.now.Add(-30*day)))
		},
		"a transcript that is a folder": func(c *cleaner) {
			p := filepath.Join(c.folder("ses_old"), "memory", "transcript.json")
			c.must(os.Remove(p))
			c.must(os.Mkdir(p, 0o755))
			c.must(os.Chtimes(p, c.now.Add(-30*day), c.now.Add(-30*day)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCleaner(t, store.NewMemory())
			with(c)
			c.must(os.WriteFile(config.HistoryPath(), nil, 0o600))
			if n := c.cleanUp(ctx, c.now); n != 0 {
				t.Errorf("%d deleted", n)
			}
			if _, err := c.Store.GetSession(ctx, "ses_old"); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Store.GetTask(ctx, "tsk_ses_old"); err != nil {
				t.Fatal(err)
			}
			if !fileExists(c.folder("ses_old")) {
				t.Fatal("its folder is gone")
			}
		})
	}
}

// A month passes with the conversation open in a terminal, or with a command
// of it running, and nothing else happening.
func TestCleanupKeepsWhatIsOpenForLong(t *testing.T) {
	ctx := context.Background()
	month := func(c *cleaner) int {
		later := c.now.Add(30 * day)
		c.watched(cleanupClock{Days: 7, Seen: later.Add(-time.Hour), To: later.Add(-3 * day)})
		return c.cleanUp(ctx, later)
	}
	c := newCleaner(t, store.NewMemory())
	h := httptest.NewServer(c.API.Handler())
	defer h.Close()
	stream, err := client.New(h.URL).StreamNotifications(ctx, map[string]string{"terminal": "t1", "viewing": "ses_old"})
	c.must(err)
	for i := 0; len(c.API.Viewed()) == 0 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := month(c); n != 0 || !c.has("ses_old") {
		t.Fatalf("%d deleted while it is open", n)
	}
	stream.Close()
	for i := 0; len(c.API.Viewed()) > 0 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	// Opening it was a use, also for another server or the next daemon.
	c.watched(cleanupClock{Days: 7, Seen: c.now.Add(-time.Hour), To: c.now.Add(-3 * day)})
	if n := c.cleanUp(ctx, c.now); n != 0 || !c.has("ses_old") {
		t.Fatalf("%d deleted just after it was closed", n)
	}
	if n := month(c); n != 1 || c.has("ses_old") {
		t.Fatalf("%d deleted a month after it was closed", n)
	}

	p := model.NewFake([]model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 60","run_in_background":true}`}}}, {Text: "started"}})
	c = newCleanerWith(t, store.NewMemory(), p)
	c.must(c.Store.CreateAgent(ctx, &core.Agent{ID: "agt_test", Name: "t", Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(), Sandbox: core.SandboxConfig{Executor: "local", AllowHostFS: true}, Version: 1, CreatedAt: c.now, UpdatedAt: c.now}))
	ex := core.DefaultExecutionConfig()
	ex.PermissionMode = core.PermBypass
	c.must(c.Store.CreateTask(ctx, &core.Task{ID: "tsk_sh", AgentID: "agt_test", SessionID: "ses_old", State: core.TaskAccepted, Input: "go", Execution: ex, CreatedAt: c.now, Version: 1}))
	c.must(c.executor.Run(ctx, "tsk_sh"))
	if k := waitTask(t, c.Server, "tsk_sh"); k.State != core.TaskCompleted || c.shells.Running("ses_old") != 1 {
		t.Fatalf("%s %s, shells %+v, output %q", k.State, k.Error, c.shells.List("ses_old"), k.Result)
	}
	if n := month(c); n != 0 || !c.has("ses_old") {
		t.Fatalf("%d deleted while its command runs", n)
	}
	for _, sh := range c.shells.List("ses_old") {
		c.shells.Kill(sh.ID)
	}
	for i := 0; c.shells.Running("ses_old") > 0 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
}

// What a conversation started may still write to it, however long ago it was.
func TestCleanupKeepsWhoWaitsForAnother(t *testing.T) {
	ctx := context.Background()
	by := &core.SpawnOrigin{SessionID: "ses_old", Notify: true}
	mirror := func(c *cleaner, edit func(*core.Session)) {
		s := &core.Session{ID: "box:ses_there", MachineID: "machine-test", Version: 1, CreatedAt: c.now.Add(-30 * day),
			Remote: &core.RemoteRef{Host: "box", SessionID: "ses_there", Status: "idle", LastTaskState: core.TaskCompleted}}
		edit(s)
		c.must(c.Store.CreateSession(ctx, s))
	}
	started := func(state core.TaskState) func(*cleaner) {
		return func(c *cleaner) {
			c.session("ses_kid", 30*day, func(s *core.Session, k *core.Task) { s.SpawnedBy, k.State = by, state })
		}
	}
	for name, v := range map[string]struct {
		with func(*cleaner)
		gone int
	}{
		"it works":              {started(core.TaskRunning), 0},
		"it waits for a person": {started(core.TaskWaitingApproval), 0},
		"it is done":            {started(core.TaskCompleted), 2},
		"its command runs": {func(c *cleaner) {
			started(core.TaskCompleted)(c)
			c.shells.AgentStarted("ses_kid")
		}, 0},
		"the one that one started works": {func(c *cleaner) {
			started(core.TaskCompleted)(c)
			c.session("ses_kid2", 30*day, func(s *core.Session, k *core.Task) {
				s.SpawnedBy, k.State = &core.SpawnOrigin{SessionID: "ses_kid", Notify: true}, core.TaskRunning
			})
		}, 0},
		"a subagent of it started one": {func(c *cleaner) {
			c.session("ses_sub", 30*day, func(_ *core.Session, k *core.Task) { k.ParentTaskID = "tsk_ses_old" })
			c.session("ses_kid", 30*day, func(s *core.Session, k *core.Task) {
				s.SpawnedBy, k.State = &core.SpawnOrigin{SessionID: "ses_sub", Notify: true}, core.TaskRunning
			})
		}, 0},
		"it wrote to one that works": {func(c *cleaner) {
			c.session("ses_kid", 30*day, func(_ *core.Session, k *core.Task) {
				k.State, k.Metadata = core.TaskRunning, map[string]string{"message_from": "ses_old"}
			})
		}, 0},
		"on another host, working": {func(c *cleaner) {
			mirror(c, func(s *core.Session) {
				s.SpawnedBy, s.Remote.Status, s.Remote.LastTaskState = by, "running", core.TaskRunning
			})
		}, 0},
		"on another host, out of reach while it worked": {func(c *cleaner) {
			mirror(c, func(s *core.Session) {
				s.SpawnedBy, s.Remote.Status, s.Remote.LastTaskState = by, "unreachable", core.TaskRunning
			})
		}, 0},
		"on another host, done": {func(c *cleaner) { mirror(c, func(s *core.Session) { s.SpawnedBy = by }) }, 1},
		"it wrote to one on another host": {func(c *cleaner) {
			mirror(c, func(s *core.Session) { s.Remote.Askers, s.Remote.LastTaskState = []string{"ses_old"}, core.TaskRunning })
		}, 0},
		"its message joined a turn there": {func(c *cleaner) {
			mirror(c, func(s *core.Session) { s.Remote.Joined = []core.JoinedTurn{{TaskID: "tsk_x", SessionID: "ses_old"}} })
		}, 0},
		"it was told a day ago": {func(c *cleaner) {
			s := &core.Session{ID: "box:ses_there", Remote: &core.RemoteRef{Host: "box"}}
			if !c.executor.tellMessage(ctx, s, "ses_old", "done") {
				c.t.Fatal("not told")
			}
			c.shells.TakeNotices("ses_old") // read, or lost with the daemon
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCleaner(t, store.NewMemory())
			v.with(c)
			if n := c.cleanUp(ctx, c.now); n != v.gone || c.has("ses_old") != (v.gone == 0) {
				t.Fatalf("%d deleted, want %d", n, v.gone)
			}
		})
	}
}

// failing cannot answer for one session, or for the schedules.
type failing struct {
	*store.Memory
	session   string
	schedules bool
}

func (f *failing) ListTasks(ctx context.Context, q store.TaskFilter) ([]*core.Task, error) {
	if q.SessionID == f.session && f.session != "" {
		return nil, errors.New("cannot be read")
	}
	return f.Memory.ListTasks(ctx, q)
}

func (f *failing) ListSchedules(ctx context.Context) ([]*core.Schedule, error) {
	if f.schedules {
		return nil, errors.New("cannot be read")
	}
	return f.Memory.ListSchedules(ctx)
}

func TestCleanupKeepsWhatItCannotRead(t *testing.T) {
	f := &failing{Memory: store.NewMemory()}
	c := newCleaner(t, f)
	c.session("ses_other", 30*day, nil)
	f.schedules = true
	if n := c.cleanUp(context.Background(), c.now); n != 0 {
		t.Fatalf("%d deleted without the schedules", n)
	}
	f.schedules, f.session = false, "ses_old"
	if n := c.cleanUp(context.Background(), c.now); n != 1 || !c.has("ses_old") || c.has("ses_other") {
		t.Fatalf("%d deleted", n)
	}
}

// A machine that is used once a week still deletes, a week later.
func TestCleanupClock(t *testing.T) {
	now := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	var k cleanupClock
	step := func(after time.Duration) (time.Time, bool) {
		now = now.Add(after)
		var at time.Time
		k, at = k.next(now, 7)
		return at, !at.IsZero()
	}
	if _, ok := step(0); ok {
		t.Fatal("the first look deletes")
	}
	if _, ok := step(23 * time.Hour); ok {
		t.Fatal("less than a day")
	}
	if at, ok := step(2 * time.Hour); !ok || !at.Equal(now) {
		t.Fatal(at)
	}
	seen := now
	for range 3 {
		at, ok := step(7 * day)
		if !ok || !at.Equal(seen) {
			t.Fatalf("after a week: %v, want %v", at, seen)
		}
		seen = now
	}
	if at, _ := step(day); !at.Equal(now) {
		t.Fatalf("a day later: %v", at)
	}
	if _, ok := step(-time.Hour); ok {
		t.Fatal("the clock went back")
	}
}

// The person takes the setting away while it deletes.
func TestCleanupStopsWithTheSetting(t *testing.T) {
	c := newCleaner(t, store.NewMemory())
	for i := range 20 {
		c.session(fmt.Sprintf("ses_%d", i), 30*day, nil)
	}
	c.cleanupPause = func(context.Context) { c.setting(`{}`) }
	if n := c.cleanUp(context.Background(), c.now); n != 1 {
		t.Fatalf("%d deleted, want 1", n)
	}
}

func TestCleanupSaysWhatItDid(t *testing.T) {
	c := newCleaner(t, store.NewMemory())
	var log strings.Builder
	c.Logger = slog.New(slog.NewTextHandler(&log, nil))
	c.cleanUp(context.Background(), c.now)
	if !strings.Contains(log.String(), "conversations=1") || strings.Contains(log.String(), "asked") {
		t.Fatal(log.String())
	}
}

// CLEANUP_SCALE=10000 measures a cleanup of that many conversations, every
// tenth of them old (with ONLYBASH_TEST_DB_URL also on PostgreSQL).
func TestCleanupScale(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("CLEANUP_SCALE"))
	if n == 0 {
		t.Skip("CLEANUP_SCALE is not set")
	}
	for name, open := range map[string]func(*testing.T) store.Store{
		"file": func(t *testing.T) store.Store {
			dir := t.TempDir()
			st, err := store.OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions"), store.DefaultDeltaBytes)
			if err != nil {
				t.Fatal(err)
			}
			return st
		},
		"postgres": func(t *testing.T) store.Store { return openPostgres(t) },
	} {
		t.Run(name, func(t *testing.T) {
			c := newCleaner(t, open(t))
			for i := range n - 1 {
				c.session(fmt.Sprintf("ses_%05d", i), time.Duration(30-min(i%10, 1)*29)*day, nil)
			}
			ctx := context.Background()
			began := time.Now()
			plan := c.CleanupPlan(ctx)
			t.Logf("listing: %s, %d go", time.Since(began), len(plan.Sessions))
			// A turn somebody starts meanwhile: how long does its store wait?
			c.session("ses_busy", 0, nil)
			var worst time.Duration
			c.cleanupPause = func(context.Context) {
				at := time.Now()
				_, err := c.Store.GetSession(ctx, "ses_busy")
				c.must(err)
				worst = max(worst, time.Since(at))
			}
			began = time.Now()
			gone := c.cleanUp(ctx, c.now)
			all := time.Since(began)
			t.Logf("deleting: %d in %s, %s each, without the pauses; a read between took at most %s", gone, all, all/time.Duration(max(gone, 1)), worst)
			if gone != len(plan.Sessions) {
				t.Fatalf("%d deleted, %d listed", gone, len(plan.Sessions))
			}
		})
	}
}
