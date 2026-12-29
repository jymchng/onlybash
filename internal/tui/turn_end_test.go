package tui

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// The event that ends a turn holds the answer: the prompt is free without
// another request. One without it is asked for (card #499).
func TestTheEndOfATurnAsksForNothing(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"task_id":"tsk_1","state":"COMPLETED","output":"asked for"}`))
	}))
	defer srv.Close()
	m := &model{taskID: "tsk_1"}
	m.opts.Client = client.New(srv.URL)
	for _, tc := range []struct {
		data map[string]any
		want string
		asks int
	}{
		{map[string]any{"output": "Done."}, "Done.", 0},
		{map[string]any{"output": ""}, "asked for", 1},
		{map[string]any{}, "asked for", 1},
	} {
		asked = 0
		msg, _ := m.fetchResult(&core.Event{Type: "task.completed", TaskID: "tsk_1", Data: tc.data})().(resultMsg)
		if msg.err != nil || msg.res == nil || msg.res.Output != tc.want || asked != tc.asks {
			t.Errorf("%v: %+v after %d requests", tc.data, msg, asked)
		}
	}
}
