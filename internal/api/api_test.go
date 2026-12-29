package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

func newTestAPI(t testing.TB) (*Server, *store.Memory) {
	t.Helper()
	mem := store.NewMemory()
	srv := New(Deps{
		Config: &config.Config{
			MachineID: "machine-test",
			Transport: "memory",
			LeaseTTL:  30 * time.Second,
			DataDir:   t.TempDir(),
		},
		Store:   mem,
		Version: "test",
	})
	return srv, mem
}

func doReq(t testing.TB, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.NewDecoder(rec.Body).Decode(v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
}

func createTestAgent(t *testing.T, h http.Handler, name string) *core.Agent {
	t.Helper()
	rec := doReq(t, h, "POST", "/v1/agents", map[string]any{
		"name": name, "model": "fake-1",
		"execution": map[string]any{"mode": "autonomous"},
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent: %d %s", rec.Code, rec.Body.String())
	}
	var a core.Agent
	decodeBody(t, rec, &a)
	return &a
}

func TestAgentCRUD(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()

	agent := createTestAgent(t, h, "alpha")
	if agent.ID == "" || agent.Version != 1 {
		t.Fatalf("unexpected agent %+v", agent)
	}

	rec := doReq(t, h, "GET", "/v1/agents", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("list: %d", rec.Code)
	}
	var listed struct {
		Agents []*core.Agent `json:"agents"`
	}
	decodeBody(t, rec, &listed)
	if len(listed.Agents) != 1 {
		t.Fatalf("want 1 agent, got %d", len(listed.Agents))
	}

	rec = doReq(t, h, "GET", "/v1/agents/"+agent.ID, nil, nil)
	if rec.Code != 200 {
		t.Fatalf("get: %d", rec.Code)
	}

	rec = doReq(t, h, "PATCH", "/v1/agents/"+agent.ID, map[string]any{
		"description": "updated", "version": agent.Version,
	}, nil)
	if rec.Code != 200 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}

	// Stale version conflicts.
	rec = doReq(t, h, "PATCH", "/v1/agents/"+agent.ID, map[string]any{
		"description": "stale", "version": 99,
	}, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale patch: want 409 got %d", rec.Code)
	}

	rec = doReq(t, h, "DELETE", "/v1/agents/"+agent.ID, nil, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := doReq(t, h, "GET", "/v1/agents/"+agent.ID, nil, nil); rec.Code != 404 {
		t.Fatalf("get deleted: %d", rec.Code)
	}
}

func TestAgentValidation(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()

	cases := []struct {
		name string
		body map[string]any
		want int
	}{
		{"missing name", map[string]any{"model": "m"}, http.StatusBadRequest},
		{"missing model", map[string]any{"name": "n"}, http.StatusBadRequest},
		{"bad mode", map[string]any{"name": "n", "model": "m", "execution": map[string]any{"mode": "turbo"}}, http.StatusUnprocessableEntity},
		{"unknown field", map[string]any{"name": "n", "model": "m", "bogus": 1}, http.StatusBadRequest},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rec := doReq(t, h, "POST", "/v1/agents", c.body, nil)
			if rec.Code != c.want {
				t.Fatalf("%s: want %d got %d (%s)", c.name, c.want, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestTaskSubmissionAndIdempotency(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "tasker")

	body := map[string]any{"input": "hello"}
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", body, map[string]string{"Idempotency-Key": "k1"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}
	var first taskRef
	decodeBody(t, rec, &first)
	if first.State != core.TaskAccepted {
		t.Fatalf("state %s", first.State)
	}

	rec = doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", body, map[string]string{"Idempotency-Key": "k1"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("replay: %d", rec.Code)
	}
	var second taskRef
	decodeBody(t, rec, &second)
	if second.TaskID != first.TaskID {
		t.Fatalf("idempotency broken: %s vs %s", first.TaskID, second.TaskID)
	}
	// The key with something else in it is no second try.
	other := createTestAgent(t, h, "other")
	for agentID, input := range map[string]string{agent.ID: "delete it", other.ID: "hello"} {
		rec = doReq(t, h, "POST", "/v1/agents/"+agentID+"/tasks", map[string]any{"input": input}, map[string]string{"Idempotency-Key": "k1"})
		if rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), first.TaskID) {
			t.Errorf("%s: %d %s", input, rec.Code, rec.Body)
		}
	}

	// The task exists and is accepted.
	task, err := mem.GetTask(context.Background(), first.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.State != core.TaskAccepted {
		t.Fatalf("stored state %s", task.State)
	}
}

func TestTaskCancelIllegalTransition(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "cancel")

	now := core.Now()
	task := &core.Task{
		ID: "tsk_done", AgentID: agent.ID, State: core.TaskCompleted,
		Input: "x", CreatedAt: now, FinishedAt: &now, Version: 3,
	}
	if err := mem.CreateTask(context.Background(), task); err != nil {
		t.Fatal(err)
	}

	rec := doReq(t, h, "POST", "/v1/tasks/tsk_done/cancel", nil, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("cancel completed: want 409 got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestResultWhileRunning(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "runner")

	now := core.Now()
	if err := mem.CreateTask(context.Background(), &core.Task{
		ID: "tsk_run", AgentID: agent.ID, State: core.TaskRunning,
		Input: "x", CreatedAt: now, Version: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if rec := doReq(t, h, "GET", "/v1/tasks/tsk_run/result", nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("want 409 got %d", rec.Code)
	}
}

func TestSessionLifecycle(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "sessions")

	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create session: %d %s", rec.Code, rec.Body.String())
	}
	var sess core.Session
	decodeBody(t, rec, &sess)
	if sess.ID == "" {
		t.Fatal("no session id")
	}
	if sess.Endpoint.Subject != core.SubjectFor(sess.ID) {
		t.Fatalf("endpoint %+v", sess.Endpoint)
	}

	// Transcript absent until written.
	if rec := doReq(t, h, "GET", "/v1/sessions/"+sess.ID+"/transcript", nil, nil); rec.Code != 404 {
		t.Fatalf("transcript: want 404 got %d", rec.Code)
	}
	rec = doReq(t, h, "PUT", "/v1/sessions/"+sess.ID+"/transcript", map[string]any{
		"entries": []map[string]any{{"role": "user", "content": "hi"}},
	}, nil)
	if rec.Code != 200 {
		t.Fatalf("put transcript: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, "GET", "/v1/sessions/"+sess.ID+"/transcript", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("get transcript: %d", rec.Code)
	}

	if rec := doReq(t, h, "POST", "/v1/sessions/"+sess.ID+"/heartbeat", nil, nil); rec.Code != 204 {
		t.Fatalf("heartbeat: %d", rec.Code)
	}
	if rec := doReq(t, h, "POST", "/v1/sessions/"+sess.ID+"/close", nil, nil); rec.Code != 200 {
		t.Fatalf("close: %d", rec.Code)
	}
	if rec := doReq(t, h, "POST", "/v1/sessions/"+sess.ID+"/close", nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("close twice: want 409 got %d", rec.Code)
	}
	if rec := doReq(t, h, "POST", "/v1/sessions/"+sess.ID+"/pause", nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("pause closed: want 409 got %d", rec.Code)
	}
}

func TestApprovals(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()

	apr := &core.Approval{
		ID: core.NewID(core.PrefixApproval), TaskID: "tsk_1",
		Action: "bash", Detail: "rm -rf", State: core.ApprovalPending, RequestedAt: core.Now(),
	}
	if err := mem.CreateApproval(context.Background(), apr); err != nil {
		t.Fatal(err)
	}

	rec := doReq(t, h, "GET", "/v1/approvals?state=pending", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("list: %d", rec.Code)
	}
	var listed struct {
		Approvals []*core.Approval `json:"approvals"`
	}
	decodeBody(t, rec, &listed)
	if len(listed.Approvals) != 1 {
		t.Fatalf("want 1 approval got %d", len(listed.Approvals))
	}

	rec = doReq(t, h, "POST", "/v1/approvals/"+apr.ID+"/decision", map[string]any{"decision": "approved"}, nil)
	if rec.Code != 200 {
		t.Fatalf("decide: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, "POST", "/v1/approvals/"+apr.ID+"/decision", map[string]any{"decision": "denied"}, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("decide twice: want 409 got %d", rec.Code)
	}
	if rec := doReq(t, h, "POST", "/v1/approvals/"+apr.ID+"/decision", map[string]any{"decision": "maybe"}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid decision: want 400 got %d", rec.Code)
	}
}

func TestArtifacts(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()

	rec := doReq(t, h, "POST", "/v1/artifacts", map[string]any{
		"uri": "s3://b/x", "content_type": "text/plain", "size_bytes": 5,
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var art core.Artifact
	decodeBody(t, rec, &art)
	if rec := doReq(t, h, "GET", "/v1/artifacts/"+art.ID, nil, nil); rec.Code != 200 {
		t.Fatalf("get: %d", rec.Code)
	}
}

func TestAuth(t *testing.T) {
	t.Parallel()
	mem := store.NewMemory()
	srv := New(Deps{
		Config: &config.Config{APIToken: "sekret", MachineID: "m", LeaseTTL: time.Second},
		Store:  mem,
	})
	h := srv.Handler()

	if rec := doReq(t, h, "GET", "/v1/agents", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 got %d", rec.Code)
	}
	if rec := doReq(t, h, "GET", "/v1/agents", nil, map[string]string{"Authorization": "Bearer sekret"}); rec.Code != 200 {
		t.Fatalf("authorized: want 200 got %d", rec.Code)
	}
	// Health is always open.
	if rec := doReq(t, h, "GET", "/healthz", nil, nil); rec.Code != 200 {
		t.Fatalf("healthz: %d", rec.Code)
	}
}

func TestBodyLimit(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()

	big := make([]byte, 5<<20)
	for i := range big {
		big[i] = 'a'
	}
	req := httptest.NewRequest("POST", "/v1/agents", bytes.NewReader(big))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("want 400/413 got %d", rec.Code)
	}
}

func TestSSEStream(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "streamer")

	now := core.Now()
	if err := mem.CreateTask(context.Background(), &core.Task{
		ID: "tsk_sse", AgentID: agent.ID, State: core.TaskCompleted,
		Input: "x", CreatedAt: now, Version: 1,
	}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if err := mem.AppendEvent(context.Background(), &core.Event{
			ID: core.NewID(core.PrefixEvent), TaskID: "tsk_sse",
			Type: "task.progress", Seq: int64(i), At: core.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}

	rec := doReq(t, h, "GET", "/v1/tasks/tsk_sse/events/stream", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("stream: %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	if n := bytes.Count(rec.Body.Bytes(), []byte("data: ")); n != 3 { // the two, and how the task ended
		t.Fatalf("want 3 frames got %d: %q", n, rec.Body.String())
	}
}

// TestTaskContinuesSession verifies a task can resume an existing session so
// the conversation transcript is inherited.
func TestTaskContinuesSession(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "memory-agent")

	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create session: %d", rec.Code)
	}
	var sess core.Session
	decodeBody(t, rec, &sess)

	rec = doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", map[string]any{
		"input": "second turn", "session_id": sess.ID,
	}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}
	var ref taskRef
	decodeBody(t, rec, &ref)
	// The response reports the session so clients can keep continuing it.
	if ref.SessionID != sess.ID {
		t.Fatalf("session_id = %q, want %q", ref.SessionID, sess.ID)
	}

	task, err := mem.GetTask(context.Background(), ref.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.SessionID != sess.ID {
		t.Fatalf("task session = %q", task.SessionID)
	}
}

// TestTaskRejectsForeignSession stops one agent from reading another's memory.
func TestTaskRejectsForeignSession(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	a1 := createTestAgent(t, h, "agent-one")
	a2 := createTestAgent(t, h, "agent-two")

	rec := doReq(t, h, "POST", "/v1/agents/"+a1.ID+"/sessions", map[string]any{}, nil)
	var sess core.Session
	decodeBody(t, rec, &sess)

	rec = doReq(t, h, "POST", "/v1/agents/"+a2.ID+"/tasks", map[string]any{
		"input": "x", "session_id": sess.ID,
	}, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422 got %d", rec.Code)
	}
}

// TestTaskUnknownSession404 fails fast on a bad session id.
func TestTaskUnknownSession404(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "agent-x")
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", map[string]any{
		"input": "x", "session_id": "ses_missing",
	}, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d", rec.Code)
	}
}

// TestTaskSubagents lists the children a parent task spawned, and anchors the
// empty and not-found cases.
func TestTaskSubagents(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "parent")

	now := core.Now()
	parent := &core.Task{
		ID: "tsk_parent", AgentID: agent.ID, State: core.TaskRunning,
		Input: "delegate", CreatedAt: now, Version: 2,
	}
	if err := mem.CreateTask(context.Background(), parent); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"tsk_child_a", "tsk_child_b"} {
		if err := mem.CreateTask(context.Background(), &core.Task{
			ID: id, AgentID: agent.ID, ParentTaskID: parent.ID,
			State: core.TaskRunning, Input: "sub work " + id,
			CreatedAt: now, Version: 2,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// An unrelated task must not leak into the parent's children.
	if err := mem.CreateTask(context.Background(), &core.Task{
		ID: "tsk_other", AgentID: agent.ID, State: core.TaskRunning,
		Input: "other", CreatedAt: now, Version: 2,
	}); err != nil {
		t.Fatal(err)
	}

	rec := doReq(t, h, "GET", "/v1/tasks/"+parent.ID+"/subagents", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("subagents: %d %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Subagents []*core.Task `json:"subagents"`
	}
	decodeBody(t, rec, &listed)
	if len(listed.Subagents) != 2 {
		t.Fatalf("want 2 subagents, got %d", len(listed.Subagents))
	}
	ids := map[string]bool{}
	for _, s := range listed.Subagents {
		ids[s.ID] = true
		if s.ParentTaskID != parent.ID {
			t.Errorf("child %s parent %q", s.ID, s.ParentTaskID)
		}
	}
	if !ids["tsk_child_a"] || !ids["tsk_child_b"] {
		t.Fatalf("missing children: %v", ids)
	}

	// A task with no children returns an empty array, not null.
	rec = doReq(t, h, "GET", "/v1/tasks/tsk_other/subagents", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty subagents: %d", rec.Code)
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"subagents":[]}` {
		t.Fatalf("want empty array, got %s", body)
	}

	// An unknown parent is a 404.
	if rec := doReq(t, h, "GET", "/v1/tasks/tsk_missing/subagents", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown parent: want 404 got %d", rec.Code)
	}
}

// TestTaskNewSessionID accepts a caller-chosen UUID for a new session
// (--session-id) and refuses one already in use or not a UUID.
func TestTaskNewSessionID(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "agent-sid")
	const id = "0b6f2a4e-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	md := map[string]string{"new_session_id": "true"}
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", map[string]any{"input": "x", "session_id": "nope", "metadata": md}, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("not a UUID: want 422 got %d", rec.Code)
	}
	rec = doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", map[string]any{"input": "x", "session_id": id, "metadata": md}, nil)
	if rec.Code >= 300 {
		t.Fatalf("new UUID: got %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var other core.Session
	decodeBody(t, rec, &other)
	rec = doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", map[string]any{"input": "x", "session_id": other.ID, "metadata": md}, nil)
	if rec.Code != http.StatusConflict && rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("existing id: want 409 or 422 got %d", rec.Code)
	}
}

// TestAgentListAutoFilter is S35-5: ?auto=false hides agents labelled
// auto=true, while the default and ?auto=true list everything.
func TestAgentListAutoFilter(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, a := range []*core.Agent{
		{ID: "agt_auto", Labels: map[string]string{"auto": "true", "auto_kind": "cli"}, CreatedAt: base},
		{ID: "agt_user", Name: "hand-made", CreatedAt: base.Add(time.Second)},
	} {
		if err := mem.CreateAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	list := func(path string) []string {
		t.Helper()
		rec := doReq(t, srv.Handler(), "GET", path, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body.String())
		}
		var body struct {
			Agents []*core.Agent `json:"agents"`
		}
		decodeBody(t, rec, &body)
		ids := make([]string, len(body.Agents))
		for i, a := range body.Agents {
			ids[i] = a.ID
		}
		return ids
	}
	if got := strings.Join(list("/v1/agents"), ","); got != "agt_auto,agt_user" {
		t.Fatalf("default agents = %s, want both", got)
	}
	if got := strings.Join(list("/v1/agents?auto=true"), ","); got != "agt_auto,agt_user" {
		t.Fatalf("auto=true agents = %s, want both", got)
	}
	if got := strings.Join(list("/v1/agents?auto=false"), ","); got != "agt_user" {
		t.Fatalf("auto=false agents = %s, want agt_user", got)
	}
}

// S60-10: creating an agent with limits the local executor cannot enforce
// says so; the agent itself is still created.
func TestAgentUnenforcedLimitWarnings(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	create := func(name string, sb map[string]any) (int, map[string]any) {
		rec := doReq(t, h, "POST", "/v1/agents", map[string]any{"name": name, "model": "fake-1", "sandbox": sb}, nil)
		var out map[string]any
		decodeBody(t, rec, &out)
		return rec.Code, out
	}
	code, out := create("limited", map[string]any{"memory_limit": "512m"})
	warnings, _ := out["warnings"].([]any)
	if code != http.StatusCreated || out["id"] == "" || len(warnings) != 1 || !strings.Contains(warnings[0].(string), "memory_limit") {
		t.Fatalf("%d %v", code, out)
	}
	for name, sb := range map[string]map[string]any{"plain": {}, "docker": {"executor": "docker", "memory_limit": "512m"}} {
		if code, out := create(name, sb); code != http.StatusCreated || out["warnings"] != nil {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
}
