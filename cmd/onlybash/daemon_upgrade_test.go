package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/daemon"
)

// PRD-052 S52-3: a daemon of another version with work running is asked to
// hand over once idle, and the notice says so; the same build is left
// alone.
func TestUpgradeDaemonBusy(t *testing.T) {
	var handovers atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/runtime/info":
			_, _ = w.Write([]byte(`{"version":"0.0.1","running_tasks":1,"background_shells":2}`))
		case "/v1/runtime/handover":
			handovers.Add(1)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"draining"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	c := client.New(ts.URL)
	var out bytes.Buffer
	mgr := daemon.Manager{Home: t.TempDir(), Version: version}
	got := upgradeDaemon(context.Background(), mgr, c, &daemon.Lock{Version: "0.0.1"}, &out)
	if got != c || handovers.Load() != 1 {
		t.Fatalf("client replaced or no handover (%d)", handovers.Load())
	}
	if s := out.String(); !strings.Contains(s, "the daemon runs 0.0.1") || !strings.Contains(s, "1 task and 2 background shells running") || !strings.Contains(s, "will switch when idle") {
		t.Fatalf("notice %q", s)
	}
	out.Reset()
	if upgradeDaemon(context.Background(), mgr, c, &daemon.Lock{Version: version, BuildID: ownBuildID()}, &out) != c || out.Len() != 0 || handovers.Load() != 1 {
		t.Fatalf("same build touched: %q", out.String())
	}
}
