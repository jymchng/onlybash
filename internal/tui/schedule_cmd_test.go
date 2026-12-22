package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// S63-14: /schedule add saves nothing until it is confirmed.
func TestScheduleAddConfirms(t *testing.T) {
	saved, dir := 0, t.TempDir()
	var got core.ScheduleRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"schedules":[]}`))
			return
		}
		got = core.ScheduleRequest{}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		if r.URL.Query().Get("dry_run") != "true" {
			saved++
		}
		s, err := core.NewSchedule(got, time.Now(), time.Local)
		if err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(s.View(3, time.Local))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client, o.Workspace = client.New(srv.URL), dir
	m := newModel(o)
	m.width, m.height = 100, 30
	text := func() string { return stripANSI(strings.Join(m.history, "")) }

	m = runCmds(t, m, m.execCommandArgs("/schedule", `add --weekly "mon,wed 09:00" --permission-mode plan check the deps`))
	if h := text(); saved != 0 || m.confirmSchedule == nil || !strings.Contains(h, "Save this schedule? (y/n)") || !strings.Contains(h, "expires:") || !strings.Contains(h, "plan") {
		t.Fatalf("saved %d: %s", saved, h)
	}
	m = runCmds(t, m, m.answerSchedule("n"))
	if saved != 0 || m.confirmSchedule != nil {
		t.Fatal("n saved it")
	}
	m = runCmds(t, m, m.execCommandArgs("/schedule", "add --every 2h check"))
	m = runCmds(t, m, m.answerSchedule("y"))
	if saved != 1 || got.ProjectDir != dir || got.EverySeconds != 7200 || got.Prompt != "check" || !strings.Contains(text(), "Saved sch_") {
		t.Fatalf("saved %d %+v: %s", saved, got, text())
	}
	m = runCmds(t, m, m.execCommandArgs("/schedule", ""))
	if !strings.Contains(text(), "No schedules") {
		t.Fatal(text())
	}
	if m.execCommandArgs("/schedule", "add --nope x") != nil || m.confirmSchedule != nil {
		t.Fatal("a bad flag went on")
	}
}
