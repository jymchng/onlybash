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
		BuildID:  "abc123",
		Activity: func() (int, int) { return 2, 1 },
		Handover: func() bool { asked++; return asked > 1 },
	})
	var info map[string]any
	_ = json.Unmarshal(doReq(t, h, "GET", "/v1/runtime/info", nil, nil).Body.Bytes(), &info)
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
