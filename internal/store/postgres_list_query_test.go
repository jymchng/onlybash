package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func sessionIDs(sessions []*core.Session) []string {
	out := make([]string, len(sessions))
	for i, s := range sessions {
		out[i] = s.ID
	}
	return out
}

func agentIDs(agents []*core.Agent) []string {
	out := make([]string, len(agents))
	for i, a := range agents {
		out[i] = a.ID
	}
	return out
}

// TestPostgresListFiltersMatchMemory is S32-8: Postgres returns the same rows
// as Memory for the same filters and pages, including the generated
// project/workspace columns, roots, latest_per_session and keyset cursors.
func TestPostgresListFiltersMatchMemory(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	m := NewMemory()
	base := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	for _, task := range []*core.Task{
		{ID: "tsk_1", SessionID: "ses_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(1 * time.Second)},
		{ID: "tsk_2", SessionID: "ses_1", Metadata: map[string]string{"project_dir": "/p/x"}, CreatedAt: base.Add(2 * time.Second)},
		{ID: "tsk_3", SessionID: "ses_2", ParentTaskID: "tsk_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(3 * time.Second)},
		{ID: "tsk_4", SessionID: "ses_2", Metadata: map[string]string{"project_dir": "/project2"}, CreatedAt: base.Add(4 * time.Second)},
		{ID: "tsk_5", SessionID: "ses_3", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(5 * time.Second)},
		{ID: "tsk_6", SessionID: "ses_3", ParentTaskID: "tsk_5", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(6 * time.Second)},
		{ID: "tsk_7", SessionID: "ses_3", Metadata: map[string]string{"project_dir": "/p", "no_session_persistence": "true"}, CreatedAt: base.Add(7 * time.Second)},
		{ID: "tsk_8", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(8 * time.Second)},
	} {
		if err := m.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		if err := p.CreateTask(ctx, task); err != nil {
			t.Fatalf("postgres create task: %v", err)
		}
	}
	page := &Page{AfterCreatedAt: base.Add(2 * time.Second), AfterID: "tsk_2"}
	for i, f := range []TaskFilter{
		{},
		{ProjectDir: "/p"},
		{ProjectDir: "/p", Roots: true},
		{ProjectDir: "/p", Roots: true, LatestPerSession: true},
		{LatestPerSession: true},
		{Roots: true, Descending: true},
		{Page: page},
		{Page: page, Descending: true},
		{ProjectDir: "/p", Page: page},
		{Descending: true, Limit: 3},
		{LatestPerSession: true, Descending: true, Limit: 2},
		{ProjectDir: "/p", LatestPerSession: true, Page: page, Limit: 1},
		{ProjectDir: "/p", ExactDir: true},
		{ProjectDir: "/p", ExactDir: true, LatestPerSession: true},
		{Resumable: true},
		{ProjectDir: "/p", ExactDir: true, Resumable: true, LatestPerSession: true},
		{Resumable: true, Descending: true, Limit: 2},
		// The page applies after the newest task per session is chosen: an
		// older task of a session already listed must not come back.
		{LatestPerSession: true, Page: page, Descending: true},
		{LatestPerSession: true, Page: &Page{AfterCreatedAt: base.Add(5 * time.Second), AfterID: "tsk_5"}, Descending: true},
	} {
		want, err := m.ListTasks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.ListTasks(ctx, f)
		if err != nil {
			t.Fatalf("filter %d: %v", i, err)
		}
		t.Run(fmt.Sprintf("tasks_%d", i), func(t *testing.T) {
			assertIDs(t, taskIDs(got), taskIDs(want))
		})
	}

	for _, sess := range []*core.Session{
		{ID: "ses_1", Workspace: "/p", CreatedAt: base.Add(1 * time.Second)},
		{ID: "ses_2", Title: "named", Workspace: "/p/x", Archived: true, CreatedAt: base.Add(2 * time.Second)},
		{ID: "ses_3", Workspace: "/project2", CreatedAt: base.Add(3 * time.Second)},
		{ID: "ses_4", CreatedAt: base.Add(4 * time.Second)},
	} {
		if err := m.CreateSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
		if err := p.CreateSession(ctx, sess); err != nil {
			t.Fatalf("postgres create session: %v", err)
		}
	}
	sesPage := &Page{AfterCreatedAt: base.Add(2 * time.Second), AfterID: "ses_2"}
	for i, f := range []SessionFilter{
		{},
		{ProjectDir: "/p"},
		{ProjectDir: "/p", Limit: 1},
		{Named: true},
		{Archived: true},
		{ProjectDir: "/p", Descending: true},
		{Page: sesPage},
		{Page: sesPage, Descending: true},
		{Limit: 2, Descending: true},
	} {
		want, err := m.ListSessions(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.ListSessions(ctx, f)
		if err != nil {
			t.Fatalf("filter %d: %v", i, err)
		}
		t.Run(fmt.Sprintf("sessions_%d", i), func(t *testing.T) {
			assertIDs(t, sessionIDs(got), sessionIDs(want))
		})
	}

	for _, a := range []*core.Agent{
		{ID: "agt_1", Labels: map[string]string{"auto": "true", "auto_kind": "cli"}, CreatedAt: base.Add(1 * time.Second)},
		{ID: "agt_2", Labels: map[string]string{"auto": "true", "auto_kind": "tui"}, CreatedAt: base.Add(2 * time.Second)},
		{ID: "agt_3", Labels: map[string]string{"team": "x"}, CreatedAt: base.Add(3 * time.Second)},
		{ID: "agt_4", CreatedAt: base.Add(4 * time.Second)},
	} {
		if err := m.CreateAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
		if err := p.CreateAgent(ctx, a); err != nil {
			t.Fatalf("postgres create agent: %v", err)
		}
	}
	agtPage := &Page{AfterCreatedAt: base.Add(2 * time.Second), AfterID: "agt_2"}
	for i, f := range []AgentFilter{
		{},
		{ExcludeAuto: true},
		{Label: map[string]string{"auto": "true"}},
		{Label: map[string]string{"auto": "true"}, ExcludeAuto: true},
		{Page: agtPage},
		{Page: agtPage, Descending: true},
		{Descending: true, Limit: 2},
	} {
		want, err := m.ListAgents(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.ListAgents(ctx, f)
		if err != nil {
			t.Fatalf("filter %d: %v", i, err)
		}
		t.Run(fmt.Sprintf("agents_%d", i), func(t *testing.T) {
			assertIDs(t, agentIDs(got), agentIDs(want))
		})
	}
}
