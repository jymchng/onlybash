package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// drain runs cmd and every command it batches, returning their messages
// (ticks are skipped: they would only wait).
func drain(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(300 * time.Millisecond):
		return nil // a tick
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, drain(t, c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// Regression (PRD-002 follow-up): when a turn ended, a push notification,
// the agent poll and the reconciliation tick refreshed the agents hub with
// loadHub(false), which opens it, so the conversation was replaced by
// "Your session moved to the background". Background refreshes must only
// update an open hub.
func TestBackgroundRefreshesNeverOpenTheHub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/sessions"):
			_, _ = io.WriteString(w, `{"sessions":[]}`)
		case strings.HasPrefix(r.URL.Path, "/v1/tasks"):
			_, _ = io.WriteString(w, `{"tasks":[]}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	for name, trigger := range map[string]func(*model) tea.Cmd{
		"notification": func(m *model) tea.Cmd {
			m.notes = &client.NotificationStream{Status: 200}
			m.notePending = true
			return m.applyDebouncedNote()
		},
		"agent poll": func(m *model) tea.Cmd {
			_, cmd := m.Update(agentPollMsg{})
			return cmd
		},
		"reconcile tick": func(m *model) tea.Cmd {
			m.polling = true
			_, cmd := m.Update(notifyTickMsg{})
			return cmd
		},
	} {
		m := newModel(o)
		m.width, m.height = 100, 30
		m.notesOff = true
		for _, msg := range drain(t, trigger(&m)) {
			if _, ok := msg.(agentHubLoadedMsg); !ok {
				continue
			}
			mm, _ := m.Update(msg)
			m = mm.(model)
		}
		if m.overlay != nil {
			t.Errorf("%s opened the agents hub", name)
		}
	}
}

// ---------------------------------------------------------------------------
// Hub refresh without full scans (PRD-033)

// hubServer is a counting stand-in for the list API the hub reads. It applies
// the 032 filters the way the store does, and can act as an older server that
// ignores them.
type hubServer struct {
	tasks    []*core.Task
	sessions []*core.Session
	agents   map[string]*core.Agent
	ignore   bool // an older server: unknown parameters do not narrow

	mu        sync.Mutex
	taskGets  int
	sessGets  int
	taskRows  int
	taskBytes int
	sessBytes int
	agentGets map[string]int
	lastTask  url.Values
	lastSess  url.Values
}

func newHubServer(tasks []*core.Task, sessions []*core.Session, agents map[string]*core.Agent) *hubServer {
	return &hubServer{tasks: tasks, sessions: sessions, agents: agents, agentGets: map[string]int{}}
}

func (s *hubServer) setIgnore(v bool) {
	s.mu.Lock()
	s.ignore = v
	s.mu.Unlock()
}

func (s *hubServer) ignoring() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ignore
}

func (s *hubServer) resetCounts() {
	s.mu.Lock()
	s.taskGets, s.sessGets, s.taskRows, s.taskBytes, s.sessBytes = 0, 0, 0, 0, 0
	s.agentGets = map[string]int{}
	s.mu.Unlock()
}

func (s *hubServer) counts() (tasks, sessions int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taskGets, s.sessGets
}

func (s *hubServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/v1/tasks":
		q := r.URL.Query()
		rows := filterHubTasks(s.tasks, q, s.ignoring())
		body, _ := json.Marshal(map[string]any{"tasks": slimHubTasks(rows)})
		s.mu.Lock()
		s.taskGets++
		s.taskRows = len(rows)
		s.taskBytes += len(body)
		s.lastTask = q
		s.mu.Unlock()
		_, _ = w.Write(body)
	case r.URL.Path == "/v1/sessions":
		q := r.URL.Query()
		rows := filterHubSessions(s.sessions, q, s.ignoring())
		body, _ := json.Marshal(map[string]any{"sessions": slimHubSessions(rows)})
		s.mu.Lock()
		s.sessGets++
		s.sessBytes += len(body)
		s.lastSess = q
		s.mu.Unlock()
		_, _ = w.Write(body)
	case strings.HasPrefix(r.URL.Path, "/v1/agents/"):
		id := strings.TrimPrefix(r.URL.Path, "/v1/agents/")
		s.mu.Lock()
		s.agentGets[id]++
		s.mu.Unlock()
		ag, ok := s.agents[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		body, _ := json.Marshal(ag)
		_, _ = w.Write(body)
	default:
		_, _ = io.WriteString(w, `{}`)
	}
}

// filterHubTasks applies the task filters the store does (032).
func filterHubTasks(in []*core.Task, q url.Values, ignore bool) []*core.Task {
	roots := q.Get("roots") == "true"
	latest := q.Get("latest_per_session") == "true"
	dir := q.Get("project_dir")
	out := make([]*core.Task, 0, len(in))
	for _, t := range in {
		if !ignore {
			if roots && t.ParentTaskID != "" {
				continue
			}
			if !hubPathWithin(t.Metadata["project_dir"], dir) {
				continue
			}
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if latest && !ignore {
		newest := map[string]*core.Task{}
		for _, t := range out {
			cur := newest[t.SessionID]
			if cur == nil || t.CreatedAt.After(cur.CreatedAt) || (t.CreatedAt.Equal(cur.CreatedAt) && t.ID > cur.ID) {
				newest[t.SessionID] = t
			}
		}
		kept := out[:0]
		for _, t := range out {
			if newest[t.SessionID] == t {
				kept = append(kept, t)
			}
		}
		out = kept
	}
	return out
}

// filterHubSessions applies the session filters the store does (032).
func filterHubSessions(in []*core.Session, q url.Values, ignore bool) []*core.Session {
	dir := q.Get("project_dir")
	out := make([]*core.Session, 0, len(in))
	for _, s := range in {
		if !ignore && !hubPathWithin(s.Workspace, dir) {
			continue
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// hubPathWithin mirrors the store's project_dir semantics.
func hubPathWithin(p, dir string) bool {
	if dir == "" {
		return true
	}
	if p == dir {
		return true
	}
	return strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

// slimHubTasks is the API's slim projection: the hub reads briefs and
// metadata, not results, execution or artifacts.
func slimHubTasks(in []*core.Task) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, t := range in {
		raw, _ := json.Marshal(t)
		var row map[string]any
		_ = json.Unmarshal(raw, &row)
		for _, k := range []string{"result", "execution", "artifact_refs", "idempotency_key"} {
			delete(row, k)
		}
		out = append(out, row)
	}
	return out
}

// slimHubSessions is the API's slim projection for sessions.
func slimHubSessions(in []*core.Session) []*core.Session {
	out := make([]*core.Session, 0, len(in))
	for _, s := range in {
		cp := *s
		cp.Endpoint = core.Endpoint{}
		cp.Capabilities = nil
		cp.Resources = core.Resources{}
		out = append(out, &cp)
	}
	return out
}

// seedHubStore makes nSessions conversations of perSession tasks each, with
// subagent tasks mixed in, and spread over /p and /other. Session s owns the
// seconds [s*perSession, (s+1)*perSession), so a session's tasks never
// interleave with the next one's: the full scan and the one-per-session query
// then see the same order.
func seedHubStore(nSessions, perSession int) ([]*core.Task, []*core.Session) {
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	zero := time.Time{}
	var tasks []*core.Task
	var sessions []*core.Session
	for s := 0; s < nSessions; s++ {
		sid := fmt.Sprintf("ses_%04d", s)
		project := "/p"
		if s%3 == 0 {
			project = "/other"
		}
		title := ""
		if s%10 == 0 {
			title = fmt.Sprintf("work %d", s)
		}
		sessions = append(sessions, &core.Session{
			ID: sid, AgentID: fmt.Sprintf("agt_%04d", s), Workspace: project, Title: title,
			Model: "claude-sonnet-5-5", Provider: "anthropic", Background: s%25 == 0,
			Status: core.SessionRunning, CreatedAt: base.Add(time.Duration(s) * time.Minute),
			UpdatedAt: base.Add(time.Duration(s) * time.Minute),
		})
		for i := 0; i < perSession; i++ {
			parent := ""
			if i%5 == 4 {
				parent = fmt.Sprintf("tsk_%04d_%02d", s, i-1)
			}
			state := core.TaskCompleted
			switch {
			case s%7 == 0:
				state = core.TaskRunning
			case s%11 == 0:
				state = core.TaskWaitingApproval
			case s%13 == 0:
				state = core.TaskFailed
			}
			at := base.Add(time.Duration(s*perSession+i) * time.Second)
			t := &core.Task{
				ID: fmt.Sprintf("tsk_%04d_%02d", s, i), SessionID: sid,
				AgentID: fmt.Sprintf("agt_%04d", s), ParentTaskID: parent,
				Input:          fmt.Sprintf("please look at session %s task %d and report what changed", sid, i),
				Metadata:       map[string]string{"project_dir": project},
				State:          state,
				CreatedAt:      at,
				Execution:      core.ExecutionConfig{MaxTokens: 8192, MaxRuntimeSec: 600},
				Artifacts:      []string{fmt.Sprintf("art_%04d_%02d", s, i)},
				IdempotencyKey: fmt.Sprintf("idem-%04d-%02d", s, i),
				Result:         strings.Repeat("answer ", 20),
			}
			if state.Terminal() {
				started, finished := at, at.Add(30*time.Second)
				t.StartedAt, t.FinishedAt = &started, &finished
			} else {
				// A fixed zero start keeps the golden render free of
				// wall-clock ages.
				t.StartedAt = &zero
			}
			tasks = append(tasks, t)
		}
	}
	return tasks, sessions
}

// sameHubRows compares hub rows, leaving out what the narrow request changes
// on purpose: the task count (one row per session instead of all of them) and
// the name (resolved separately from the cache).
func sameHubRows(t *testing.T, want, got []hubSession) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("%d rows from the full scan, %d from the hub", len(want), len(got))
	}
	for i := range want {
		a, b := want[i], got[i]
		a.Tasks, b.Tasks = 0, 0
		a.Name, b.Name = "", ""
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("row %d differs:\nfull scan: %+v\nhub:       %+v", i, a, b)
		}
	}
}

// fetchHubFullScan is the hub's old fetch, kept as the benchmark baseline and
// as the reference grouping: both full lists, one after the other.
func fetchHubFullScan(ctx context.Context, c *client.Client, current string, names map[string]string, directory string) ([]hubSession, error) {
	tasks, err := c.ListTasks(ctx, map[string]string{"slim": "true"})
	if err != nil {
		return nil, err
	}
	sessions, _ := c.ListSessions(ctx, map[string]string{"slim": "true"})
	out := groupHubSessions(tasks, sessions, current, directory)
	for i := range out {
		if out[i].Host == "" {
			out[i].Name = names[out[i].AgentID]
		}
	}
	return out, nil
}

// S33-1: with the hub closed, a debounced notification and the reconciliation
// ticks issue no task or session request (the 60 s acceptance, modelled as a
// minute of ticks rather than waited out).
func TestClosedHubMakesNoRequests(t *testing.T) {
	tasks, sessions := seedHubStore(20, 3)
	hub := newHubServer(tasks, sessions, nil)
	srv := httptest.NewServer(hub)
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 30
	m.notes = &client.NotificationStream{Status: 200}
	m.notesOff = true
	m.running = true // the reconciliation tick is scheduled while work runs
	hub.resetCounts()

	m.notePending = true
	drain(t, m.applyDebouncedNote())
	for i := 0; i < 4; i++ { // four 15 s reconciliation ticks: a minute
		m.polling = true
		_, cmd := m.Update(notifyTickMsg{})
		drain(t, cmd)
	}
	m.polling = true
	_, cmd := m.Update(agentPollMsg{})
	drain(t, cmd)
	if got, sess := hub.counts(); got != 0 || sess != 0 {
		t.Fatalf("closed hub fetched %d task and %d session lists", got, sess)
	}

	// The same notification with the hub open does refresh it.
	m.overlay = &overlayState{}
	m.notePending = true
	drain(t, m.applyDebouncedNote())
	if got, sess := hub.counts(); got != 1 || sess != 1 {
		t.Fatalf("open hub fetched %d task and %d session lists, want 1 and 1", got, sess)
	}
}

// S33-3: a second notification while a fetch is in flight starts nothing, and
// the fetch landing frees the next one.
func TestHubRefreshDropsWhileFetching(t *testing.T) {
	tasks, sessions := seedHubStore(10, 2)
	hub := newHubServer(tasks, sessions, nil)
	srv := httptest.NewServer(hub)
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 30
	m.overlay = &overlayState{}
	m.notes = &client.NotificationStream{Status: 200}
	m.notesOff = true
	hub.resetCounts()

	m.notePending = true
	first := m.applyDebouncedNote()
	m.notePending = true
	second := m.applyDebouncedNote()
	var msgs []tea.Msg
	msgs = append(msgs, drain(t, first)...)
	msgs = append(msgs, drain(t, second)...)
	if got, sess := hub.counts(); got != 1 || sess != 1 {
		t.Fatalf("two notifications started %d task and %d session lists, want 1 and 1", got, sess)
	}

	for _, msg := range msgs {
		if _, ok := msg.(agentHubLoadedMsg); ok {
			m = update(t, m, msg)
		}
	}
	if m.hubLoading {
		t.Fatal("the loaded message must clear the in-flight guard")
	}
	m.notePending = true
	drain(t, m.applyDebouncedNote())
	if got, sess := hub.counts(); got != 2 || sess != 2 {
		t.Fatalf("after the fetch, refresh fetched %d task and %d session lists, want 2 and 2", got, sess)
	}
}

// The hub asks for exactly what it draws: roots, the newest task per session,
// slim rows, and the directory when one is set.
func TestHubRequestsExactlyWhatItDraws(t *testing.T) {
	tasks, sessions := seedHubStore(5, 2)
	hub := newHubServer(tasks, sessions, nil)
	srv := httptest.NewServer(hub)
	defer srv.Close()
	if _, _, err := fetchHubSessions(context.Background(), client.New(srv.URL), "", nil, "/p"); err != nil {
		t.Fatal(err)
	}
	hub.mu.Lock()
	taskQ, sessQ := hub.lastTask, hub.lastSess
	hub.mu.Unlock()
	for k, want := range map[string]string{"roots": "true", "latest_per_session": "true", "slim": "true", "project_dir": "/p"} {
		if got := taskQ.Get(k); got != want {
			t.Fatalf("task query %s=%q, want %q", k, got, want)
		}
	}
	for k, want := range map[string]string{"slim": "true", "project_dir": "/p"} {
		if got := sessQ.Get(k); got != want {
			t.Fatalf("session query %s=%q, want %q", k, got, want)
		}
	}
}

// S33-4: three refreshes look each unknown agent up once.
func TestHubAgentNamesFetchedOnce(t *testing.T) {
	tasks, sessions := seedHubStore(10, 2)
	agents := map[string]*core.Agent{}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("agt_%04d", i)
		agents[id] = &core.Agent{ID: id, Name: fmt.Sprintf("agent %d", i)}
	}
	hub := newHubServer(tasks, sessions, agents)
	srv := httptest.NewServer(hub)
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 30
	m.overlay = &overlayState{}

	for i := 0; i < 3; i++ {
		cmd := m.loadHub(true)
		if cmd == nil {
			t.Fatalf("refresh %d did not start", i)
		}
		for _, msg := range drain(t, cmd) {
			if loaded, ok := msg.(agentHubLoadedMsg); ok {
				m = update(t, m, loaded)
			}
		}
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	for id := range agents {
		if got := hub.agentGets[id]; got != 1 {
			t.Fatalf("%s fetched %d times, want once", id, got)
		}
	}
	if m.agentNames["agt_0001"] != "agent 1" {
		t.Fatalf("names were not folded into the model: %v", m.agentNames)
	}
}

// The rendered hub is byte-identical whether its rows come from the old full
// scan or the hub's narrow request.
func TestHubRenderGolden(t *testing.T) {
	tasks, sessions := seedHubStore(40, 5)
	hub := newHubServer(tasks, sessions, nil)
	srv := httptest.NewServer(hub)
	defer srv.Close()
	c := client.New(srv.URL)
	ctx := context.Background()

	hub.setIgnore(true)
	fullTasks, err := c.ListTasks(ctx, map[string]string{"slim": "true"})
	if err != nil {
		t.Fatal(err)
	}
	fullSessions, err := c.ListSessions(ctx, map[string]string{"slim": "true"})
	if err != nil {
		t.Fatal(err)
	}
	before := groupHubSessions(fullTasks, fullSessions, "ses_0001", "")

	hub.setIgnore(false)
	after, _, err := fetchHubSessions(ctx, c, "ses_0001", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	render := func(rows []hubSession) string {
		m := agentModel()
		m.overlay = &overlayState{sessions: rows}
		return m.renderAgentHub(100, 40)
	}
	if got, want := render(after), render(before); got != want {
		t.Fatalf("hub changed:\n--- full scan\n%s\n--- narrow\n%s", want, got)
	}
}

// BenchmarkHubRefresh measures one hub refresh over 10k tasks and 1k sessions:
// the old full scan (both lists, sequentially) against the hub's request.
func BenchmarkHubRefresh(b *testing.B) {
	tasks, sessions := seedHubStore(1000, 10)
	hub := newHubServer(tasks, sessions, nil)
	srv := httptest.NewServer(hub)
	defer srv.Close()
	c := client.New(srv.URL)
	ctx := context.Background()
	names := map[string]string{}
	known := map[string]bool{}
	for i := 0; i < 1000; i++ {
		id := fmt.Sprintf("agt_%04d", i)
		names[id] = fmt.Sprintf("agent %d", i)
		known[id] = true
	}

	cases := []struct {
		name   string
		ignore bool
		fetch  func(context.Context) ([]hubSession, error)
	}{
		{"full-scan", true, func(ctx context.Context) ([]hubSession, error) {
			return fetchHubFullScan(ctx, c, "ses_0001", names, "/p")
		}},
		{"narrow", false, func(ctx context.Context) ([]hubSession, error) {
			rows, _, err := fetchHubSessions(ctx, c, "ses_0001", known, "/p")
			return rows, err
		}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			hub.setIgnore(tc.ignore)
			hub.resetCounts()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rows, err := tc.fetch(ctx)
				if err != nil || len(rows) == 0 {
					b.Fatalf("refresh: %d rows, %v", len(rows), err)
				}
			}
			b.StopTimer()
			hub.mu.Lock()
			taskBytes, sessBytes := hub.taskBytes, hub.sessBytes
			hub.mu.Unlock()
			b.ReportMetric(float64(taskBytes)/float64(b.N), "task-bytes/op")
			b.ReportMetric(float64(taskBytes+sessBytes)/float64(b.N), "total-bytes/op")
		})
	}
}
