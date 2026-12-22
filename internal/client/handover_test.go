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
