package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/daemon"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// PRD-052 S52-3: a daemon of another version with work running is asked to
// hand over once idle, and the notice says so; the same build is left
// alone.
func TestUpgradeDaemonBusy(t *testing.T) {
	var handovers, tasks, shells atomic.Int32
	open := `,"capabilities":["handover.open"]`
	tasks.Store(1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/runtime/info":
			fmt.Fprintf(w, `{"version":"0.0.1","running_tasks":%d,"background_shells":%d%s}`, tasks.Load(), shells.Load(), open)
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
	t.Setenv(sandbox.InCommand, "")
	got := upgradeDaemon(context.Background(), mgr, c, &daemon.Lock{Version: "0.0.1"}, &out)
	if got != c || handovers.Load() != 1 {
		t.Fatalf("client replaced or no handover (%d)", handovers.Load())
	}
	if s := out.String(); !strings.Contains(s, "the daemon runs 0.0.1") || !strings.Contains(s, "1 task and 0 background shells running") || !strings.Contains(s, "will switch when idle") {
		t.Fatalf("notice %q", s)
	}
	// Card #501: one up to v0.8.207 took no prompt once it was asked, not even
	// while a question waited for its person, so it is not asked while it works.
	open = ""
	shells.Store(2)
	out.Reset()
	if upgradeDaemon(context.Background(), mgr, c, &daemon.Lock{Version: "0.0.1"}, &out) != c || handovers.Load() != 1 || !strings.Contains(out.String(), "2 background shells running; the next start of onlybash after that switches it") {
		t.Fatalf("with shells: %d handovers, %q", handovers.Load(), out.String())
	}
	out.Reset()
	if upgradeDaemon(context.Background(), mgr, c, &daemon.Lock{Version: version, BuildID: ownBuildID()}, &out) != c || out.Len() != 0 || handovers.Load() != 1 {
		t.Fatalf("same build touched: %q", out.String())
	}
	// Card #485: a command of the agent does not ask, and leaves an idle one
	// alone too: the daemon would wait for the turn, and the turn for it.
	t.Setenv(sandbox.InCommand, "1")
	for _, n := range []int32{0, 1} {
		tasks.Store(n)
		shells.Store(0)
		out.Reset()
		if upgradeDaemon(context.Background(), mgr, c, &daemon.Lock{Version: "0.0.1"}, &out) != c || handovers.Load() != 1 || !strings.Contains(out.String(), "the daemon runs 0.0.1") || strings.Contains(out.String(), "will switch") {
			t.Errorf("in a command, %d tasks: %d handovers, %q", n, handovers.Load(), out.String())
		}
	}
}

// Card #209: `onlybash update` stops no running turn or background shell. The
// lock names this test's own process, so a restart would end it.
func TestUpdateLeavesAWorkingDaemonAlone(t *testing.T) {
	var handovers, shells atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/runtime/handover" {
			handovers.Add(1)
		}
		open := `,"capabilities":["handover.open"]`
		if shells.Load() > 0 {
			open = "" // a daemon up to v0.8.207
		}
		fmt.Fprintf(w, `{"version":"v0.0.1","running_tasks":1,"background_shells":%d%s}`, shells.Load(), open)
	}))
	defer ts.Close()
	mgr := daemon.Manager{Home: t.TempDir(), Version: version}
	if err := mgr.WriteLock(daemon.Lock{PID: os.Getpid(), Version: "v0.0.1", URL: ts.URL}); err != nil {
		t.Fatal(err)
	}
	// The last one is run by the agent, whose turn the daemon would wait for.
	for n, want := range []string{"1 task and 0 background shells run", "1 task and 1 background shell run", "1 task and 0 background shells run"} {
		shells.Store(int32(n % 2))
		t.Setenv(sandbox.InCommand, []string{"", "", "1"}[n])
		var out, errs bytes.Buffer
		st := mgr.Status(context.Background())
		if !st.Running {
			t.Fatal("the fake daemon does not answer")
		}
		switchDaemon(mgr, st, "v0.0.2", &out, &errs)
		if s := out.String(); handovers.Load() != 1 || errs.Len() > 0 || !strings.Contains(s, "stays on v0.0.1 while "+want) || strings.Contains(s, "switches to v0.0.2 afterwards") != (n == 0) || strings.Contains(s, "the next start of onlybash after that switches it to v0.0.2") != (n > 0) {
			t.Errorf("%d handovers, %q %q", handovers.Load(), s, errs.String())
		}
	}
}

// Card #508: a computer that is only used over SSH kept the daemon of the old
// version for as long as another one was connected: `daemon ensure`, which an
// SSH connection runs, did not ask it to make way.
func TestEnsureAsksAnOldDaemonToMakeWay(t *testing.T) {
	var handovers atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/runtime/handover" {
			handovers.Add(1)
		}
		fmt.Fprint(w, `{"version":"v0.0.1","running_tasks":1,"background_shells":0,"capabilities":["handover.open"]}`)
	}))
	defer ts.Close()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv(sandbox.InCommand, "")
	mgr := daemon.Manager{Home: home, Version: version}
	if err := mgr.WriteLock(daemon.Lock{PID: os.Getpid(), Version: "v0.0.1", URL: ts.URL}); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := runDaemonCmd([]string{"ensure", "--json"}, &out, &errs); code != exitOK {
		t.Fatalf("code %d: %s", code, errs.String())
	}
	var lock struct{ URL, Version string }
	if err := json.Unmarshal(out.Bytes(), &lock); err != nil || lock.URL != ts.URL || lock.Version != "v0.0.1" {
		t.Errorf("the answer is read by a program: %q %v", out.String(), err)
	}
	if handovers.Load() != 1 || !strings.Contains(errs.String(), "will switch when idle") {
		t.Errorf("%d handovers, %q", handovers.Load(), errs.String())
	}
}
