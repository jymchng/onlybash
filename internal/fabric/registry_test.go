package fabric

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// testClock is a manually advanced clock shared by tests.
type testClock struct {
	t time.Time
}

func (c *testClock) now() time.Time { return c.t }

func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)}
}

func sessionFor(id, agent string, status core.SessionStatus, heartbeat time.Time) *core.Session {
	return &core.Session{
		ID:          id,
		AgentID:     agent,
		MachineID:   "machine-a",
		Status:      status,
		HeartbeatAt: heartbeat,
		Endpoint:    core.Endpoint{Transport: "memory", Subject: core.SubjectFor(id)},
	}
}

func TestRegistryRegisterSetsLeaseAndHeartbeat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", 30*time.Second, clk.now)

	sess := sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{})
	if err := r.Register(ctx, sess, 10*time.Second); err != nil {
		t.Fatalf("Register: %v", err)
	}

	got, err := fs.GetSession(ctx, "ses_1")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.Status != core.SessionRunning {
		t.Errorf("status = %q, want running", got.Status)
	}
	if !got.HeartbeatAt.Equal(clk.t) {
		t.Errorf("heartbeat = %v, want %v", got.HeartbeatAt, clk.t)
	}
	if want := clk.t.Add(10 * time.Second); !got.LeaseExpiry.Equal(want) {
		t.Errorf("lease = %v, want %v", got.LeaseExpiry, want)
	}
	if got.Endpoint.Subject != core.SubjectFor("ses_1") {
		t.Errorf("subject = %q, want inbox subject", got.Endpoint.Subject)
	}
}

func TestRegistryRegisterDefaultsLease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", 45*time.Second, clk.now)

	if err := r.Register(ctx, sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{}), 0); err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, _ := fs.GetSession(ctx, "ses_1")
	if want := clk.t.Add(45 * time.Second); !got.LeaseExpiry.Equal(want) {
		t.Errorf("lease = %v, want default %v", got.LeaseExpiry, want)
	}
}

func TestRegistryResolvePrecedence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		seed         []*core.Session
		dest         core.Party
		wantSession  string
		wantErr      bool
		wantErrNoRte bool
	}{
		{
			name: "exact session wins over agent",
			seed: []*core.Session{
				sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{}),
				sessionFor("ses_2", "agent-a", core.SessionRunning, time.Time{}),
			},
			dest:        core.Party{SessionID: "ses_1", AgentID: "agent-a"},
			wantSession: "ses_1",
		},
		{
			name: "agent prefers idle over running",
			seed: []*core.Session{
				sessionFor("ses_1", "agent-a", core.SessionRunning, time.Time{}),
				sessionFor("ses_2", "agent-a", core.SessionIdle, time.Time{}),
			},
			dest:        core.Party{AgentID: "agent-a"},
			wantSession: "ses_2",
		},
		{
			name: "agent prefers running over busy",
			seed: []*core.Session{
				sessionFor("ses_1", "agent-a", core.SessionBusy, time.Time{}),
				sessionFor("ses_2", "agent-a", core.SessionRunning, time.Time{}),
			},
			dest:        core.Party{AgentID: "agent-a"},
			wantSession: "ses_2",
		},
		{
			name: "same status prefers recent heartbeat",
			seed: []*core.Session{
				sessionFor("ses_1", "agent-a", core.SessionRunning, time.Unix(100, 0)),
				sessionFor("ses_2", "agent-a", core.SessionRunning, time.Unix(200, 0)),
			},
			dest:        core.Party{AgentID: "agent-a"},
			wantSession: "ses_2",
		},
		{
			name: "expired exact session falls back to agent",
			seed: []*core.Session{
				{
					ID: "ses_old", AgentID: "agent-a", Status: core.SessionRunning,
					LeaseExpiry: time.Unix(50, 0),
				},
				sessionFor("ses_2", "agent-a", core.SessionRunning, time.Time{}),
			},
			dest:        core.Party{SessionID: "ses_old", AgentID: "agent-a"},
			wantSession: "ses_2",
		},
		{
			name: "offline status is not live",
			seed: []*core.Session{
				{ID: "ses_1", AgentID: "agent-a", Status: core.SessionOffline},
			},
			dest:         core.Party{AgentID: "agent-a"},
			wantErr:      true,
			wantErrNoRte: true,
		},
		{
			name:         "unknown agent has no route",
			seed:         nil,
			dest:         core.Party{AgentID: "missing"},
			wantErr:      true,
			wantErrNoRte: true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			clk := newTestClock()
			clk.t = time.Unix(1000, 0)
			fs := newFakeStore()
			fs.now = clk.now
			r := newRegistryWithClock(fs, "machine-a", time.Minute, clk.now)
			for _, s := range tc.seed {
				fs.setSession(s)
			}
			ep, sess, err := r.Resolve(ctx, tc.dest)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Resolve: want error, got nil")
				}
				if tc.wantErrNoRte && !errors.Is(err, ErrNoRoute) {
					t.Fatalf("Resolve: err = %v, want ErrNoRoute", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if sess.ID != tc.wantSession {
				t.Fatalf("resolved %q, want %q", sess.ID, tc.wantSession)
			}
			if ep.Subject != core.SubjectFor(tc.wantSession) {
				t.Errorf("subject = %q, want %q", ep.Subject, core.SubjectFor(tc.wantSession))
			}
		})
	}
}

func TestRegistryHeartbeatExtendsLease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", 30*time.Second, clk.now)

	if err := r.Register(ctx, sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{}), 10*time.Second); err != nil {
		t.Fatalf("Register: %v", err)
	}
	clk.t = clk.t.Add(5 * time.Second)
	if err := r.Heartbeat(ctx, "ses_1", 20*time.Second); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	got, _ := fs.GetSession(ctx, "ses_1")
	if want := clk.t.Add(20 * time.Second); !got.LeaseExpiry.Equal(want) {
		t.Errorf("lease = %v, want %v", got.LeaseExpiry, want)
	}
	if !got.HeartbeatAt.Equal(clk.t) {
		t.Errorf("heartbeat = %v, want %v", got.HeartbeatAt, clk.t)
	}
}

func TestRegistryHeartbeatUnknown(t *testing.T) {
	t.Parallel()
	fs := newFakeStore()
	r := newRegistryWithClock(fs, "machine-a", time.Minute, time.Now)
	err := r.Heartbeat(context.Background(), "ses_missing", time.Minute)
	if !errors.Is(err, ErrNoRoute) {
		t.Fatalf("err = %v, want ErrNoRoute", err)
	}
}

func TestRegistryUnregister(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", time.Minute, clk.now)

	if err := r.Register(ctx, sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{}), time.Minute); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Unregister(ctx, "ses_1"); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	if _, _, err := r.Resolve(ctx, core.Party{SessionID: "ses_1"}); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("Resolve after unregister: err = %v, want ErrNoRoute", err)
	}
	// Unregistering twice is not an error.
	if err := r.Unregister(ctx, "ses_1"); err != nil {
		t.Fatalf("second Unregister: %v", err)
	}
}

func TestRegistrySweepExpiresLeases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", 10*time.Second, clk.now)

	if err := r.Register(ctx, sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{}), 10*time.Second); err != nil {
		t.Fatalf("Register ses_1: %v", err)
	}
	if err := r.Register(ctx, sessionFor("ses_2", "agent-b", core.SessionIdle, time.Time{}), time.Hour); err != nil {
		t.Fatalf("Register ses_2: %v", err)
	}

	clk.t = clk.t.Add(11 * time.Second)
	expired, err := r.Sweep(ctx, clk.t)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(expired) != 1 || expired[0] != "ses_1" {
		t.Fatalf("expired = %v, want [ses_1]", expired)
	}
	if _, _, err := r.Resolve(ctx, core.Party{SessionID: "ses_1"}); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("expired session still resolvable: %v", err)
	}
	if _, sess, err := r.Resolve(ctx, core.Party{SessionID: "ses_2"}); err != nil || sess.ID != "ses_2" {
		t.Fatalf("live session lost: sess=%v err=%v", sess, err)
	}
}

func TestRegistrySweepPrunesStoreExpired(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", time.Minute, clk.now)

	// A session that exists only in the store (registered elsewhere) and has
	// already lapsed.
	fs.setSession(&core.Session{
		ID: "ses_remote", AgentID: "agent-r", Status: core.SessionRunning,
		HeartbeatAt: time.Unix(100, 0), LeaseExpiry: time.Unix(150, 0),
	})
	clk.t = time.Unix(200, 0)
	expired, err := r.Sweep(ctx, clk.t)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(expired) != 1 || expired[0] != "ses_remote" {
		t.Fatalf("expired = %v, want [ses_remote]", expired)
	}
	if _, _, err := r.Resolve(ctx, core.Party{SessionID: "ses_remote"}); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("expired remote session still resolvable: %v", err)
	}
}

func TestRegistryListReturnsLive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", time.Minute, clk.now)

	if err := r.Register(ctx, sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{}), time.Minute); err != nil {
		t.Fatalf("Register: %v", err)
	}
	fs.setSession(&core.Session{
		ID: "ses_stale", AgentID: "agent-b", Status: core.SessionRunning,
		LeaseExpiry: time.Unix(1, 0),
	})
	list, err := r.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != "ses_1" {
		t.Fatalf("List = %v, want only ses_1", sessionIDs(list))
	}
}

func TestRegistryResolvesStoreOnlySessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", time.Minute, clk.now)

	// Registered by another process: not in this registry's index.
	fs.setSession(sessionFor("ses_remote", "agent-r", core.SessionRunning, clk.t))
	ep, sess, err := r.Resolve(ctx, core.Party{AgentID: "agent-r"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if sess.ID != "ses_remote" || ep.Subject != core.SubjectFor("ses_remote") {
		t.Fatalf("resolved %v %v, want ses_remote", sess, ep)
	}
}

func TestRegistryUpdateStatus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clk := newTestClock()
	fs := newFakeStore()
	fs.now = clk.now
	r := newRegistryWithClock(fs, "machine-a", time.Minute, clk.now)
	if err := r.Register(ctx, sessionFor("ses_1", "agent-a", core.SessionIdle, time.Time{}), time.Minute); err != nil {
		t.Fatalf("Register: %v", err)
	}

	if err := UpdateSessionStatus(ctx, r, "ses_1", core.SessionPaused); err != nil {
		t.Fatalf("UpdateSessionStatus: %v", err)
	}
	got, _ := fs.GetSession(ctx, "ses_1")
	if got.Status != core.SessionPaused {
		t.Errorf("status = %q, want paused", got.Status)
	}

	// Unknown sessions surface ErrNoRoute through the helper.
	if err := UpdateSessionStatus(ctx, r, "ses_missing", core.SessionIdle); !errors.Is(err, ErrNoRoute) {
		t.Errorf("err = %v, want ErrNoRoute", err)
	}
}

func TestSubjectMatches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern, subject string
		want             bool
	}{
		{"agent.task.completed", "agent.task.completed", true},
		{"agent.task.completed", "agent.task.failed", false},
		{"agent.task.*", "agent.task.completed", true},
		{"agent.task.*", "agent.task.completed.extra", false},
		{"agent.>", "agent.task.completed", true},
		{"agent.>", "agent", false},
		{"*", "anything.at.all", true},
		{"agent.task.completed*", "agent.task.completed", true},
		{"completed*", "completed", true},
		{"agent.session.ses_1.inbox", "agent.session.ses_1.inbox", true},
	}
	for _, tc := range tests {
		if got := subjectMatches(tc.pattern, tc.subject); got != tc.want {
			t.Errorf("subjectMatches(%q, %q) = %v, want %v", tc.pattern, tc.subject, got, tc.want)
		}
	}
}

func sessionIDs(sessions []*core.Session) []string {
	out := make([]string, len(sessions))
	for i, s := range sessions {
		out[i] = s.ID
	}
	return out
}

// A mirror of a session on another host is not a fabric endpoint.
func TestRegistrySkipsMirrors(t *testing.T) {
	st := newFakeStore()
	ctx := context.Background()
	now := time.Now()
	m := &core.Session{ID: "box:ses_1", Status: core.SessionRunning, LeaseExpiry: now.Add(time.Hour), Remote: &core.RemoteRef{Host: "box", SessionID: "ses_1"}}
	if err := st.CreateSession(ctx, m); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(st, "m-a", time.Minute)
	list, err := r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("mirror listed: %+v", list)
	}
	if _, _, err := r.Resolve(ctx, core.Party{SessionID: "box:ses_1"}); err == nil {
		t.Fatal("a mirror resolved to an endpoint")
	}
}
