package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// stubWorkflows satisfies the Workflows interface for the list-route tests;
// only Get is ever called.
type stubWorkflows struct {
	Workflows
	run *core.WorkflowRun
}

func (s stubWorkflows) Get(ctx context.Context, runID string) (*core.WorkflowRun, error) {
	return s.run, nil
}

// errorResponse is the API's error envelope.
type errorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeError(t *testing.T, body []byte) errorResponse {
	t.Helper()
	var e errorResponse
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("decode error %q: %v", body, err)
	}
	return e
}

// seedListFixture creates the rows the list routes need to reach their query
// parsing: an agent, a session, a task, a checkpoint and an event.
func seedListFixture(t *testing.T, srv *Server, mem *store.Memory) {
	t.Helper()
	ctx := context.Background()
	agent := createTestAgent(t, srv.Handler(), "queries")
	now := core.Now()
	sess := &core.Session{ID: "ses_q", AgentID: agent.ID, Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now}
	if err := mem.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	task := &core.Task{ID: "tsk_q", AgentID: agent.ID, SessionID: sess.ID, State: core.TaskCreated, Input: "x", CreatedAt: now}
	if err := mem.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := mem.PutCheckpoint(ctx, &core.Checkpoint{ID: "ckpt_q", SessionID: sess.ID, TaskID: task.ID, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := mem.AppendEvent(ctx, &core.Event{ID: "evt_q", TaskID: task.ID, Type: "task.started", At: now}); err != nil {
		t.Fatal(err)
	}
	srv.SetWorkflows(stubWorkflows{run: &core.WorkflowRun{ID: "wfr_q"}})
}

// TestListQueryRejectsInvalidValues is S32-1: junk, negative and over-max
// values are a 400 naming the parameter, on every list route, instead of
// being silently ignored.
func TestListQueryRejectsInvalidValues(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	seedListFixture(t, srv, mem)
	h := srv.Handler()

	basePaths := []string{
		"/v1/agents",
		"/v1/sessions",
		"/v1/tasks",
		"/v1/tasks/tsk_q/events",
		"/v1/tasks/tsk_q/subagents",
		"/v1/sessions/ses_q/checkpoints",
		"/v1/workflow-runs/wfr_q/events",
	}
	for _, base := range basePaths {
		for _, bad := range []string{"abc", "-1", "1001"} {
			t.Run(base+"?limit="+bad, func(t *testing.T) {
				rec := doReq(t, h, "GET", base+"?limit="+bad, nil, nil)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
				}
				e := decodeError(t, rec.Body.Bytes())
				if e.Error.Code != "invalid_request" || !strings.Contains(e.Error.Message, `"limit"`) {
					t.Fatalf("error = %+v, want invalid_request naming limit", e.Error)
				}
			})
		}
	}

	// The limit boundary itself is accepted.
	for _, ok := range []string{"0", "1000"} {
		if rec := doReq(t, h, "GET", "/v1/agents?limit="+ok, nil, nil); rec.Code != http.StatusOK {
			t.Fatalf("limit=%s = %d: %s", ok, rec.Code, rec.Body.String())
		}
	}

	badBools := []struct {
		method, path, param string
	}{
		{"GET", "/v1/sessions?alive=maybe", "alive"},
		{"GET", "/v1/sessions?slim=maybe", "slim"},
		{"GET", "/v1/sessions?count=maybe", "count"},
		{"GET", "/v1/tasks?slim=maybe", "slim"},
		{"GET", "/v1/tasks?roots=maybe", "roots"},
		{"GET", "/v1/tasks?latest_per_session=maybe", "latest_per_session"},
		{"GET", "/v1/agents?auto=maybe", "auto"},
		{"GET", "/v1/agents?slim=maybe", "slim"},
		{"DELETE", "/v1/sessions/ses_q?on_host=maybe", "on_host"},
	}
	for _, c := range badBools {
		t.Run(c.path, func(t *testing.T) {
			rec := doReq(t, h, c.method, c.path, nil, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			e := decodeError(t, rec.Body.Bytes())
			if e.Error.Code != "invalid_request" || !strings.Contains(e.Error.Message, `"`+c.param+`"`) {
				t.Fatalf("error = %+v, want invalid_request naming %s", e.Error, c.param)
			}
		})
	}

	for _, c := range []struct{ path, param string }{
		{"/v1/tasks?order=bogus", "order"},
		{"/v1/tasks?after=bogus", "after"},
		{"/v1/agents?after=" + url.QueryEscape("eyJ0Ijoibm90LWEtdGltZSIsImkiOiJhZ3RfMSJ9"), "after"},
	} {
		t.Run(c.path, func(t *testing.T) {
			rec := doReq(t, h, "GET", c.path, nil, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			e := decodeError(t, rec.Body.Bytes())
			if e.Error.Code != "invalid_request" || !strings.Contains(e.Error.Message, `"`+c.param+`"`) {
				t.Fatalf("error = %+v, want invalid_request naming %s", e.Error, c.param)
			}
		})
	}
}

// TestProjectDirFilterBeforeLimit is S32-2: 100 sessions outside /p are older
// than 50 inside it, so a limit applied before the project filter returns
// nothing. It must return all 50 matching sessions.
func TestProjectDirFilterBeforeLimit(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 100; i++ {
		id := fmt.Sprintf("ses_out_%03d", i)
		if err := mem.CreateSession(ctx, &core.Session{ID: id, Workspace: "/other", CreatedAt: base.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("ses_in_%03d", i)
		if err := mem.CreateSession(ctx, &core.Session{ID: id, Workspace: "/p/sub", CreatedAt: base.Add(time.Duration(100+i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	rec := doReq(t, srv.Handler(), "GET", "/v1/sessions?project_dir=/p&limit=50", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Sessions []*core.Session `json:"sessions"`
	}
	decodeBody(t, rec, &body)
	if len(body.Sessions) != 50 {
		t.Fatalf("sessions = %d, want 50", len(body.Sessions))
	}
	for _, s := range body.Sessions {
		if s.Workspace != "/p/sub" {
			t.Fatalf("session %s has workspace %q, want under /p", s.ID, s.Workspace)
		}
	}
}

// TestAliveFilterInStore is S32-3: with the handler's duplicate alive filter
// gone, the store-filtered alive session is still the one returned by
// limit=1 even though a dead session is older.
func TestAliveFilterInStore(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := mem.CreateSession(ctx, &core.Session{
		ID: "ses_dead", Status: core.SessionRunning, LeaseExpiry: base.Add(-time.Hour), CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mem.CreateSession(ctx, &core.Session{
		ID: "ses_alive", Status: core.SessionRunning, LeaseExpiry: core.Now().Add(time.Hour), CreatedAt: base.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	rec := doReq(t, srv.Handler(), "GET", "/v1/sessions?alive=true&limit=1", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Sessions []*core.Session `json:"sessions"`
	}
	decodeBody(t, rec, &body)
	if len(body.Sessions) != 1 || body.Sessions[0].ID != "ses_alive" {
		t.Fatalf("sessions = %+v, want just ses_alive", body.Sessions)
	}
}

// TestTaskPagingCursor is S32-4: paging with a keyset cursor returns every task
// once, in order, and deleting the last row of a page does not break the next
// page because the cursor needs no lookup.
func TestTaskPagingCursor(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		sid := fmt.Sprintf("ses_page_%d", i)
		if err := mem.CreateSession(ctx, &core.Session{ID: sid, CreatedAt: base}); err != nil {
			t.Fatal(err)
		}
		if err := mem.CreateTask(ctx, &core.Task{
			ID: fmt.Sprintf("tsk_page_%d", i), SessionID: sid, State: core.TaskCreated, Input: "x",
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	path := "/v1/tasks?limit=2"
	for page := 0; ; page++ {
		rec := doReq(t, srv.Handler(), "GET", path, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("page %d: %d %s", page, rec.Code, rec.Body.String())
		}
		var body struct {
			Tasks []*core.Task `json:"tasks"`
			Next  string       `json:"next_cursor"`
		}
		decodeBody(t, rec, &body)
		for _, task := range body.Tasks {
			got = append(got, task.ID)
		}
		if page == 0 {
			// Delete the last item of the page the cursor points at.
			if _, err := mem.PurgeSession(ctx, body.Tasks[len(body.Tasks)-1].SessionID); err != nil {
				t.Fatal(err)
			}
		}
		if body.Next == "" {
			break
		}
		path = "/v1/tasks?limit=2&after=" + url.QueryEscape(body.Next)
	}
	want := []string{"tsk_page_0", "tsk_page_1", "tsk_page_2", "tsk_page_3", "tsk_page_4"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tasks = %v, want %v", got, want)
	}

	// The cursor is bound to the order it was made under: mixing is a 400.
	rec := doReq(t, srv.Handler(), "GET", "/v1/tasks?limit=2", nil, nil)
	var first struct {
		Next string `json:"next_cursor"`
	}
	decodeBody(t, rec, &first)
	if first.Next == "" {
		t.Fatal("first page has no cursor")
	}
	rec = doReq(t, srv.Handler(), "GET", "/v1/tasks?limit=2&order=desc&after="+url.QueryEscape(first.Next), nil, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `after`) {
		t.Fatalf("mixed order = %d %s, want 400 naming after", rec.Code, rec.Body.String())
	}

	// Descending pages come newest first.
	var desc []string
	path = "/v1/tasks?limit=2&order=desc"
	for {
		rec := doReq(t, srv.Handler(), "GET", path, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("desc page: %d %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Tasks []*core.Task `json:"tasks"`
			Next  string       `json:"next_cursor"`
		}
		decodeBody(t, rec, &body)
		for _, task := range body.Tasks {
			desc = append(desc, task.ID)
		}
		if body.Next == "" {
			break
		}
		path = "/v1/tasks?limit=2&order=desc&after=" + url.QueryEscape(body.Next)
	}
	wantDesc := []string{"tsk_page_4", "tsk_page_3", "tsk_page_2", "tsk_page_0"}
	if strings.Join(desc, ",") != strings.Join(wantDesc, ",") {
		t.Fatalf("desc tasks = %v, want %v", desc, wantDesc)
	}
}

// TestSlimTaskProjection is S32-5: slim task rows omit the heavy fields and
// keep input and metadata.
func TestSlimTaskProjection(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	task := &core.Task{
		ID: "tsk_proj", AgentID: "agt_1", SessionID: "ses_1", State: core.TaskCompleted,
		Input: "the brief", Result: "the answer",
		Execution:      core.ExecutionConfig{Mode: core.ModeAutonomous, MaxTurns: 3},
		Artifacts:      []string{"art_1"},
		IdempotencyKey: "idem-1",
		Metadata:       map[string]string{"project_dir": "/p"},
		CreatedAt:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := mem.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}

	rec := doReq(t, srv.Handler(), "GET", "/v1/tasks?slim=true", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	rows := body.Tasks
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	for _, k := range []string{"result", "execution", "artifact_refs", "idempotency_key"} {
		if _, ok := rows[0][k]; ok {
			t.Fatalf("slim row still has %q: %v", k, rows[0])
		}
	}
	for _, k := range []string{"task_id", "input", "metadata"} {
		if _, ok := rows[0][k]; !ok {
			t.Fatalf("slim row lost %q: %v", k, rows[0])
		}
	}

	rec = doReq(t, srv.Handler(), "GET", "/v1/tasks", nil, nil)
	if !strings.Contains(rec.Body.String(), `"result":"the answer"`) || !strings.Contains(rec.Body.String(), `"idempotency_key":"idem-1"`) {
		t.Fatalf("full row is missing fields: %s", rec.Body.String())
	}
}

// TestAgentLabelAndAutoFilters is S32-10: repeated ?label=k=v values filter in
// the store, limit applies after them, and ?auto=false drops self-created
// agents.
func TestAgentLabelAndAutoFilters(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	agents := []*core.Agent{
		{ID: "agt_cli_1", Labels: map[string]string{"auto": "true", "auto_kind": "cli"}, CreatedAt: base},
		{ID: "agt_tui", Labels: map[string]string{"auto": "true", "auto_kind": "tui"}, CreatedAt: base.Add(time.Second)},
		{ID: "agt_user", Labels: map[string]string{"auto_kind": "cli"}, CreatedAt: base.Add(2 * time.Second)},
		{ID: "agt_cli_2", Labels: map[string]string{"auto": "true", "auto_kind": "cli"}, CreatedAt: base.Add(3 * time.Second)},
	}
	for _, a := range agents {
		if err := mem.CreateAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
	}

	rec := doReq(t, srv.Handler(), "GET", "/v1/agents?label=auto=true&label=auto_kind=cli", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Agents []*core.Agent `json:"agents"`
	}
	decodeBody(t, rec, &listed)
	if len(listed.Agents) != 2 || listed.Agents[0].ID != "agt_cli_1" || listed.Agents[1].ID != "agt_cli_2" {
		t.Fatalf("agents = %+v, want the two cli auto agents", listed.Agents)
	}

	rec = doReq(t, srv.Handler(), "GET", "/v1/agents?label=auto=true&label=auto_kind=cli&limit=1", nil, nil)
	var page struct {
		Agents []*core.Agent `json:"agents"`
		Next   string        `json:"next_cursor"`
	}
	decodeBody(t, rec, &page)
	if len(page.Agents) != 1 || page.Agents[0].ID != "agt_cli_1" || page.Next == "" {
		t.Fatalf("limited page = %+v next %q, want agt_cli_1 and a cursor", page.Agents, page.Next)
	}

	rec = doReq(t, srv.Handler(), "GET", "/v1/agents?auto=false", nil, nil)
	decodeBody(t, rec, &listed)
	if len(listed.Agents) != 1 || listed.Agents[0].ID != "agt_user" {
		t.Fatalf("auto=false agents = %+v, want just agt_user", listed.Agents)
	}

	rec = doReq(t, srv.Handler(), "GET", "/v1/agents?label=bogus", nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("label=bogus = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if e := decodeError(t, rec.Body.Bytes()); !strings.Contains(e.Error.Message, `"label"`) {
		t.Fatalf("error = %+v, want it to name label", e.Error)
	}
}

// TestSlimAgentProjection covers the agents row of the slim projection table.
func TestSlimAgentProjection(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	if err := mem.CreateAgent(ctx, &core.Agent{
		ID: "agt_slim", Name: "slim", Model: "m",
		SystemPrompt: "long prompt",
		Execution:    core.ExecutionConfig{Mode: core.ModeAutonomous, MaxTurns: 4},
		Sandbox:      core.SandboxConfig{Executor: "docker", Image: "img"},
		CreatedAt:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	rec := doReq(t, srv.Handler(), "GET", "/v1/agents?slim=true", nil, nil)
	var body struct {
		Agents []map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Agents) != 1 {
		t.Fatalf("agents = %d, want 1", len(body.Agents))
	}
	for _, k := range []string{"system_prompt", "sandbox", "execution"} {
		if _, ok := body.Agents[0][k]; ok {
			t.Fatalf("slim agent still has %q: %v", k, body.Agents[0])
		}
	}
	if body.Agents[0]["name"] != "slim" || body.Agents[0]["model"] != "m" {
		t.Fatalf("slim agent lost identity fields: %v", body.Agents[0])
	}
}
