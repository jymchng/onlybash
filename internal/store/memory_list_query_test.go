package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// TestMemoryRootsProjectOrder is S32-7: roots drops subagent tasks, and with
// project_dir and the descending order the newest top-level task of the
// project comes first.
func TestMemoryRootsProjectOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, task := range []*core.Task{
		{ID: "tsk_1", SessionID: "ses_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(1 * time.Second)},
		{ID: "tsk_2", SessionID: "ses_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(2 * time.Second)},
		{ID: "tsk_3", SessionID: "ses_2", ParentTaskID: "tsk_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(3 * time.Second)},
		{ID: "tsk_4", SessionID: "ses_3", Metadata: map[string]string{"project_dir": "/other"}, CreatedAt: base.Add(4 * time.Second)},
		{ID: "tsk_5", SessionID: "ses_4", Metadata: map[string]string{"project_dir": "/p/x"}, CreatedAt: base.Add(5 * time.Second)},
	} {
		if err := m.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	got, err := m.ListTasks(ctx, TaskFilter{Roots: true})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, taskIDs(got), []string{"tsk_1", "tsk_2", "tsk_4", "tsk_5"})

	got, err = m.ListTasks(ctx, TaskFilter{Roots: true, ProjectDir: "/p", Descending: true})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, taskIDs(got), []string{"tsk_5", "tsk_2", "tsk_1"})
}

// TestMemoryLatestPerSession is S32-9: one task per session, the newest after
// roots and project_dir, and a session with no matching task is absent.
func TestMemoryLatestPerSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, task := range []*core.Task{
		{ID: "tsk_1", SessionID: "ses_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(1 * time.Second)},
		{ID: "tsk_2", SessionID: "ses_1", Metadata: map[string]string{"project_dir": "/other"}, CreatedAt: base.Add(2 * time.Second)},
		{ID: "tsk_3", SessionID: "ses_2", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(3 * time.Second)},
		{ID: "tsk_4", SessionID: "ses_3", ParentTaskID: "tsk_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(4 * time.Second)},
		{ID: "tsk_5", SessionID: "ses_3", ParentTaskID: "tsk_1", Metadata: map[string]string{"project_dir": "/p"}, CreatedAt: base.Add(5 * time.Second)},
	} {
		if err := m.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	got, err := m.ListTasks(ctx, TaskFilter{ProjectDir: "/p", LatestPerSession: true})
	if err != nil {
		t.Fatal(err)
	}
	// ses_1 keeps tsk_1: its newer tsk_2 is outside /p. ses_3 keeps tsk_5.
	assertIDs(t, taskIDs(got), []string{"tsk_1", "tsk_3", "tsk_5"})

	got, err = m.ListTasks(ctx, TaskFilter{ProjectDir: "/p", Roots: true, LatestPerSession: true})
	if err != nil {
		t.Fatal(err)
	}
	// ses_3 has only subagent tasks in /p, so it is absent.
	assertIDs(t, taskIDs(got), []string{"tsk_1", "tsk_3"})

	got, err = m.ListTasks(ctx, TaskFilter{ProjectDir: "/p", LatestPerSession: true, Descending: true})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, taskIDs(got), []string{"tsk_5", "tsk_3", "tsk_1"})
}

// TestMemoryLatestPerSessionMatchesFullScan is the PRD-032 acceptance
// property at hub scale: roots+latest_per_session+project_dir over 10k tasks
// and 1k sessions returns the same newest task per session as grouping a full
// scan by session.
func TestMemoryLatestPerSessionMatchesFullScan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for s := 0; s < 1000; s++ {
		sid := fmt.Sprintf("ses_%04d", s)
		if err := m.CreateSession(ctx, &core.Session{ID: sid, CreatedAt: base.Add(time.Duration(s) * time.Second)}); err != nil {
			t.Fatal(err)
		}
		project := "/p"
		if s%3 == 0 {
			project = "/other"
		}
		for i := 0; i < 10; i++ {
			parent := ""
			if i > 0 && i%4 == 0 {
				parent = "tsk_parent"
			}
			if err := m.CreateTask(ctx, &core.Task{
				ID:           fmt.Sprintf("tsk_%04d_%02d", s, i),
				SessionID:    sid,
				ParentTaskID: parent,
				Metadata:     map[string]string{"project_dir": project},
				CreatedAt:    base.Add(time.Duration(s*10+i) * time.Second),
			}); err != nil {
				t.Fatal(err)
			}
		}
	}

	got, err := m.ListTasks(ctx, TaskFilter{Roots: true, LatestPerSession: true, ProjectDir: "/p"})
	if err != nil {
		t.Fatal(err)
	}
	gotBySession := make(map[string]string, len(got))
	for _, task := range got {
		gotBySession[task.SessionID] = task.ID
	}

	// The same answer by grouping a full scan.
	all, err := m.ListTasks(ctx, TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	wantBySession := map[string]string{}
	newest := map[string]*core.Task{}
	for _, task := range all {
		if task.ParentTaskID != "" || !pathWithin(task.Metadata["project_dir"], "/p") {
			continue
		}
		if cur, ok := newest[task.SessionID]; !ok || task.CreatedAt.After(cur.CreatedAt) {
			newest[task.SessionID] = task
		}
	}
	for sid, task := range newest {
		wantBySession[sid] = task.ID
	}
	if len(gotBySession) != len(wantBySession) {
		t.Fatalf("sessions = %d, want %d", len(gotBySession), len(wantBySession))
	}
	for sid, id := range wantBySession {
		if gotBySession[sid] != id {
			t.Fatalf("session %s: got %q, want %q", sid, gotBySession[sid], id)
		}
	}
}
