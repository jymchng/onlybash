package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func TestAgentReplayTerminalSnapshotWithoutEvent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		state core.TaskState
		err   string
		want  string
	}{
		{"failed", core.TaskFailed, "provider unavailable", "provider unavailable"},
		{"failed without diagnostic", core.TaskFailed, "", "Task failed without an error message"},
		{"cancelled", core.TaskCancelled, "context canceled", "■ Interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, withEvents := range []bool{false, true} {
				r := newAgentReplay(ptr(agentModel()))
				first := replayTask{ID: "t1", Input: "first prompt", State: tc.state, Error: tc.err}
				if withEvents {
					first.Events = []*core.Event{
						{TaskID: "t1", Seq: 1, Type: "context.compacting"},
						{TaskID: "t1", Seq: 2, Type: "context.compacted"},
					}
				}
				r.apply([]replayTask{first})
				if r.unsettled() || r.m.running || !r.ended["t1"] {
					t.Fatalf("withEvents=%v: terminal snapshot left replay running", withEvents)
				}
				body := stripANSI(r.m.conversationBody())
				if strings.Count(body, tc.want) != 1 {
					t.Fatalf("withEvents=%v: expected one terminal diagnostic %q: %s", withEvents, tc.want, body)
				}
				if withEvents && r.seq["t1"] != 2 {
					t.Fatalf("did not drain all events: seq=%d", r.seq["t1"])
				}
				r.apply([]replayTask{first})
				if got := stripANSI(r.m.conversationBody()); got != body {
					t.Fatalf("repeated poll duplicated terminal rendering: %s", got)
				}
				r.apply([]replayTask{first, {ID: "t2", Input: "next prompt", State: core.TaskCompleted, Events: []*core.Event{{TaskID: "t2", Seq: 1, Type: "task.completed"}}, Output: "next answer"}})
				if !r.ended["t2"] || r.unsettled() || !strings.Contains(r.m.conversationBody(), "next answer") {
					t.Fatalf("later turn blocked: %s", r.m.conversationBody())
				}
			}
		})
	}
}

func TestAgentReplayRecordedTerminalWinsOverSnapshot(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{"task.failed", "task.cancelled", "task.completed"} {
		t.Run(typ, func(t *testing.T) {
			r := newAgentReplay(ptr(agentModel()))
			r.apply([]replayTask{{ID: "t1", Input: "go", State: core.TaskFailed, Error: "snapshot error must not be shown", Output: "done", Events: []*core.Event{
				{TaskID: "t1", Seq: 1, Type: "model.delta", Data: map[string]any{"text": "partial answer"}},
				{TaskID: "t1", Seq: 2, Type: typ, Data: map[string]any{"error": "recorded failure"}},
				{TaskID: "t1", Seq: 3, Type: "task.failed", Data: map[string]any{"error": "duplicate terminal"}},
			}}})
			body := stripANSI(r.m.conversationBody())
			if r.unsettled() || r.m.running || r.seq["t1"] != 2 || strings.Contains(body, "snapshot error") || strings.Contains(body, "duplicate terminal") {
				t.Fatalf("recorded terminal not respected: %s", body)
			}
			if typ == "task.failed" && strings.Count(body, "recorded failure") != 1 {
				t.Fatalf("recorded diagnostic missing or duplicated: %s", body)
			}
		})
	}
}

func TestAgentReplayRunningSnapshotWaitsForTerminal(t *testing.T) {
	t.Parallel()
	r := newAgentReplay(ptr(agentModel()))
	first := replayTask{ID: "t1", Input: "go", State: core.TaskRunning, Events: []*core.Event{{TaskID: "t1", Seq: 1, Type: "model.delta", Data: map[string]any{"text": "partial"}}}}
	next := replayTask{ID: "t2", Input: "next", State: core.TaskRunning}
	r.apply([]replayTask{first, next})
	if !r.unsettled() || !r.m.running || r.begun["t2"] {
		t.Fatal("running snapshot should still block later turns")
	}
	first.State, first.Error, first.Events = core.TaskFailed, "late failure", nil
	r.apply([]replayTask{first, next})
	if !r.ended["t1"] || !r.begun["t2"] || !strings.Contains(r.m.conversationBody(), "late failure") {
		t.Fatalf("terminal snapshot did not unblock later turn: %s", r.m.conversationBody())
	}
	body := stripANSI(r.m.conversationBody())
	partial, failure := strings.Index(body, "partial"), strings.Index(body, "late failure")
	if partial < 0 || partial >= failure {
		t.Fatalf("partial answer must precede snapshot failure: %s", body)
	}
}

func TestLoadReplayTasksPreservesFailureAndAllEvents(t *testing.T) {
	t.Parallel()
	for _, state := range []core.TaskState{core.TaskFailed, core.TaskCancelled} {
		t.Run(string(state), func(t *testing.T) {
			const eventCount = 1200
			events := make([]*core.Event, eventCount)
			for i := range events {
				events[i] = &core.Event{TaskID: "t1", Seq: int64(i + 8), Type: "model.delta", Data: map[string]any{"text": "."}}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch req.URL.Path {
				case "/v1/tasks":
					_ = json.NewEncoder(w).Encode(map[string]any{"tasks": []*core.Task{{ID: "t1", State: state, Error: "snapshot diagnostic"}}})
				case "/v1/tasks/t1/events":
					if req.URL.Query().Get("after_seq") != "7" || req.URL.Query().Get("limit") != "" {
						t.Errorf("expected all events after cursor, got %s", req.URL.RawQuery)
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"events": events})
				default:
					t.Errorf("unexpected request: %s", req.URL)
					http.NotFound(w, req)
				}
			}))
			defer srv.Close()
			r := newAgentReplay(ptr(agentModel()))
			r.seq["t1"] = 7
			tasks, err := loadReplayTasks(context.Background(), client.New(srv.URL), "ses_x", r.cursor())
			if err != nil {
				t.Fatal(err)
			}
			if len(tasks) != 1 || tasks[0].Error != "snapshot diagnostic" || len(tasks[0].Events) != eventCount {
				t.Fatalf("snapshot diagnostic or events lost: %+v", tasks)
			}
			r.apply(tasks)
			if r.unsettled() || r.m.running || r.seq["t1"] != int64(eventCount+7) {
				t.Fatalf("replay settled before consuming all events: seq=%d", r.seq["t1"])
			}
		})
	}
}
