package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// PRD-052: a daemon_handover refusal is waited out: the client reconnects
// (to the next daemon) and the request succeeds there; Rebase copies
// follow the rebind. Without a reconnect function the refusal is returned.
func TestHandoverRetryRebinds(t *testing.T) {
	var oldHits atomic.Int64
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"version":"new","path":%q}`, r.URL.Path)
	}))
	defer next.Close()
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oldHits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"error":{"code":"daemon_handover","message":"switching","retry_after_ms":1}}`)
	}))
	defer old.Close()

	reconnects := 0
	c := New(old.URL, WithReconnect(func(context.Context) (string, error) {
		reconnects++
		if reconnects < 2 {
			return old.URL, nil // the old daemon has not exited yet
		}
		return next.URL, nil
	}))
	sub := c.Rebase("/v1/remote/hosts/box")
	info, err := c.RuntimeInfo(context.Background())
	if err != nil || info.Version != "new" || oldHits.Load() != 2 || c.BaseURL() != next.URL {
		t.Fatalf("info %+v err %v old hits %d base %s", info, err, oldHits.Load(), c.BaseURL())
	}
	if sub.BaseURL() != next.URL+"/v1/remote/hosts/box" {
		t.Fatalf("rebased copy did not follow: %s", sub.BaseURL())
	}

	plain := New(old.URL)
	_, err = plain.RuntimeInfo(context.Background())
	if e, ok := err.(*APIError); !IsDaemonHandover(err) || !ok || e.RetryAfterMS != 1 {
		t.Fatalf("without reconnect: %v", err)
	}
}

// Card #209: a terminal left open while `onlybash update` or `restart`
// replaced an idle daemon sends what is typed next to the new one. A poll does
// not look for it: that would start the daemon again after `onlybash stop`.
func TestRestartedDaemonIsFoundAgain(t *testing.T) {
	var hits atomic.Int64
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `{"task_id":"tsk_1"}`)
	}))
	defer next.Close()
	old := httptest.NewServer(http.NotFoundHandler())
	old.Close()
	reconnects := 0
	c := New(old.URL, WithReconnect(func(context.Context) (string, error) {
		reconnects++
		return next.URL, nil
	}))
	if _, err := c.RuntimeInfo(context.Background()); err == nil || reconnects != 0 {
		t.Fatalf("a poll: %v, %d reconnects", err, reconnects)
	}
	ref, err := c.SubmitTask(context.Background(), "agt_1", TaskSubmit{Input: "hi"}, "")
	if err != nil || ref.TaskID != "tsk_1" || hits.Load() != 1 || reconnects != 1 {
		t.Fatalf("%+v %v, %d requests, %d reconnects", ref, err, hits.Load(), reconnects)
	}
	next.Close() // still nobody there: the error, after one more try
	if err := c.CancelTask(context.Background(), "tsk_1"); err == nil || reconnects != 2 {
		t.Fatalf("%v, %d reconnects", err, reconnects)
	}
}
