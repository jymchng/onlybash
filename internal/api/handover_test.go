package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

// PRD-052 S52-2: the daemon reports its build and activity, and accepts a
// handover once; a plain server has no handover.
func TestRuntimeInfoAndHandover(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	if rec := doReq(t, h, "POST", "/v1/runtime/handover", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("plain server handover: %d", rec.Code)
	}
	asked := 0
	srv.SetDaemonControl(&DaemonControl{
		BuildID:  func() string { return "abc123" },
		Activity: func() (int, int) { return 2, 1 },
		Handover: func() bool { asked++; return asked > 1 },
	})
	var info map[string]any
	_ = json.Unmarshal(doReq(t, h, "GET", "/v1/runtime/info", nil, nil).Body.Bytes(), &info)
	if r, _ := info["retries"].(map[string]any); r["requests"] != 9.0 || r["streams"] != 4.0 || r["max_wait_ms"] != 300000.0 {
		t.Errorf("retries %v", info["retries"])
	}
	if info["build_id"] != "abc123" || info["running_tasks"] != float64(2) || info["background_shells"] != float64(1) {
		t.Fatalf("info %v", info)
	}
	rec := doReq(t, h, "POST", "/v1/runtime/handover", nil, nil)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusAccepted || out["already_requested"] != false {
		t.Fatalf("handover: %d %v", rec.Code, out)
	}
	_ = json.Unmarshal(doReq(t, h, "POST", "/v1/runtime/handover", nil, nil).Body.Bytes(), &out)
	if out["already_requested"] != true {
		t.Fatalf("second handover: %v", out)
	}
}

// While a handover drains the daemon, new tasks, runs and resumes are
// refused with 503 daemon_handover and a retry hint; reads still work.
func TestDrainingRefusesNewWork(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	draining := true
	srv.SetDaemonControl(&DaemonControl{Draining: func() bool { return draining }})
	for _, path := range []string{"/v1/agents/agt_x/tasks", "/v1/tasks/tsk_x/resume", "/v1/sessions/ses_x/workflows", "/v1/workflow-runs/wfr_x/resume"} {
		rec := doReq(t, h, "POST", path, map[string]any{"input": "hi"}, nil)
		var out struct {
			Error struct {
				Code         string `json:"code"`
				RetryAfterMS int    `json:"retry_after_ms"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusServiceUnavailable || out.Error.Code != "daemon_handover" || out.Error.RetryAfterMS != handoverRetryMS || rec.Header().Get("Retry-After") == "" {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if rec := doReq(t, h, "GET", "/v1/runtime/info", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("reads refused: %d", rec.Code)
	}
	draining = false
	if rec := doReq(t, h, "POST", "/v1/agents/agt_x/tasks", map[string]any{"input": "hi"}, nil); rec.Code == http.StatusServiceUnavailable {
		t.Fatal("refused after the drain ended")
	}
}
