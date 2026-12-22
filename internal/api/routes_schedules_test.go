package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

type fakeSchedules struct{ calls []string }

func (f *fakeSchedules) do(op, id string) (*core.ScheduleView, error) {
	f.calls = append(f.calls, op+" "+id)
	if id == "sch_none" {
		return nil, fmt.Errorf("get schedule: %w", store.ErrNotFound)
	}
	return &core.ScheduleView{Schedule: &core.Schedule{ID: id}}, nil
}

func (f *fakeSchedules) Create(_ context.Context, in core.ScheduleRequest, dry bool) (*core.ScheduleView, error) {
	if in.Prompt == "" {
		return nil, fmt.Errorf("%w: no prompt", core.ErrInvalidSchedule)
	}
	return f.do(fmt.Sprintf("create dry=%t", dry), "sch_1")
}
func (f *fakeSchedules) List(context.Context) ([]*core.ScheduleView, error) {
	return []*core.ScheduleView{}, nil
}
func (f *fakeSchedules) Get(_ context.Context, id string) (*core.ScheduleView, error) {
	return f.do("get", id)
}
func (f *fakeSchedules) Delete(_ context.Context, id string) error {
	_, err := f.do("delete", id)
	return err
}
func (f *fakeSchedules) Pause(_ context.Context, id string) (*core.ScheduleView, error) {
	return f.do("pause", id)
}
func (f *fakeSchedules) Resume(_ context.Context, id string) (*core.ScheduleView, error) {
	return f.do("resume", id)
}
func (f *fakeSchedules) RunNow(_ context.Context, id string) (*core.ScheduleView, error) {
	return f.do("run", id)
}
func (f *fakeSchedules) Active(context.Context) (int, time.Time) {
	return 2, time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
}

// S63-13
func TestScheduleRoutes(t *testing.T) {
	srv, _ := newTestAPI(t)
	call := func(method, path, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	if code, _ := call("GET", "/v1/schedules", ""); code != http.StatusNotFound {
		t.Fatalf("without a scheduler: %d", code)
	}
	f := &fakeSchedules{}
	srv.SetSchedules(f)
	for _, c := range []struct {
		method, path, body string
		code               int
		call               string
	}{
		{"GET", "/v1/schedules", "", 200, ""},
		{"POST", "/v1/schedules?dry_run=true", `{"prompt":"x","every_seconds":60}`, 201, "create dry=true sch_1"},
		{"POST", "/v1/schedules", `{"prompt":"x","every_seconds":60}`, 201, "create dry=false sch_1"},
		{"POST", "/v1/schedules", `{}`, 422, ""},
		{"GET", "/v1/schedules/sch_1", "", 200, "get sch_1"},
		{"GET", "/v1/schedules/sch_none", "", 404, "get sch_none"},
		{"POST", "/v1/schedules/sch_1/pause", "", 200, "pause sch_1"},
		{"POST", "/v1/schedules/sch_1/resume", "", 200, "resume sch_1"},
		{"POST", "/v1/schedules/sch_1/run", "", 200, "run sch_1"},
		{"DELETE", "/v1/schedules/sch_1", "", 204, "delete sch_1"},
	} {
		f.calls = nil
		code, body := call(c.method, c.path, c.body)
		if code != c.code || strings.Join(f.calls, ";") != c.call {
			t.Errorf("%s %s: %d %s, calls %q", c.method, c.path, code, body, f.calls)
		}
	}
	if _, body := call("GET", "/v1/runtime/info", ""); !strings.Contains(body, `"active_schedules":2`) || !strings.Contains(body, `"next_schedule_at":"2026-03-02T09:00:00Z"`) {
		t.Errorf("runtime info: %s", body)
	}
}
