package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// S63-13: add needs a person at a terminal, and saves only after "y".
func TestScheduleAddNeedsATerminalAndAYes(t *testing.T) {
	requests, saved := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("dry_run") != "true" {
			saved++
		}
		var in core.ScheduleRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		s, err := core.NewSchedule(in, time.Now(), time.Local)
		if err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(s.View(3, time.Local))
	}))
	defer srv.Close()
	was := scheduleTerminal
	defer func() { scheduleTerminal = was }()
	add := func(terminal bool, answer string) (int, string) {
		scheduleTerminal = func() bool { return terminal }
		var out, errb bytes.Buffer
		code := scheduleAdd([]string{"--every", "2h", "--server", srv.URL, "check"}, strings.NewReader(answer), &out, &errb)
		return code, out.String() + errb.String()
	}
	if code, text := add(false, "y\n"); code == exitOK || requests != 0 || !strings.Contains(text, "needs a terminal") {
		t.Fatalf("without a terminal: %d, %d requests, %s", code, requests, text)
	}
	for _, answer := range []string{"n\n", "\n", ""} {
		if code, _ := add(true, answer); code == exitOK || saved != 0 {
			t.Fatalf("answer %q saved it", answer)
		}
	}
	code, text := add(true, "y\n")
	if code != exitOK || saved != 1 {
		t.Fatalf("%d saved %d: %s", code, saved, text)
	}
	for _, want := range []string{"expires:", "next:", "refused", "After a reboot or `onlybash stop`, nothing runs"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
}
