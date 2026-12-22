package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

// PRD-052: /restart-daemon lists what it stops and asks; "y" restarts and
// rebinds the shared client to the next daemon; "n" keeps it. A
// daemon.handover notice rebinds once the old daemon has gone.
func TestRestartDaemonConfirmsAndRebinds(t *testing.T) {
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"old","running_tasks":1,"background_shells":2}`)
	}))
	defer busy.Close()
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound) // no notification stream: fine
	}))
	defer next.Close()
	c := client.New(busy.URL, client.WithReconnect(func(context.Context) (string, error) { return next.URL, nil }))
	restarts := 0
	o := plainOpts()
	o.Client = c
	o.RestartDaemon = func(context.Context) error { restarts++; return nil }
	m := newModel(o)
	m.width, m.height = 100, 30

	m = runCmds(t, m, m.execCommandArgs("/restart-daemon", ""))
	if h := stripANSI(strings.Join(m.history, "")); !m.confirmRestart || !strings.Contains(h, "Restarting stops 1 running task and 2 background shells. Restart the daemon? (y/n)") {
		t.Fatalf("no confirmation: %s", h)
	}
	m.answerRestart("n")
	if restarts != 0 || m.confirmRestart {
		t.Fatal("n restarted")
	}
	m = runCmds(t, m, m.execCommandArgs("/restart-daemon", ""))
	m = runCmds(t, m, m.answerRestart("y"))
	if restarts != 1 || c.BaseURL() != next.URL {
		t.Fatalf("restarts %d base %s", restarts, c.BaseURL())
	}
	if h := stripANSI(strings.Join(m.history, "")); !strings.Contains(h, "↻ daemon restarted · "+next.URL) {
		t.Fatalf("no restart row: %s", h)
	}

	// A handover notice: rebinds to the next daemon.
	c.Rebind(busy.URL)
	m = runCmds(t, m, m.handleNote(client.Notification{Type: "daemon.handover", State: "exiting"}))
	if c.BaseURL() != next.URL || !strings.Contains(stripANSI(strings.Join(m.history, "")), "switched to the newer build") {
		t.Fatalf("handover did not rebind: %s", c.BaseURL())
	}

	// Without the per-user daemon the command explains itself.
	p := newModel(plainOpts())
	if p.execCommandArgs("/restart-daemon", "") != nil || !strings.Contains(strings.Join(p.history, ""), "does not use the per-user daemon") {
		t.Fatal("named server")
	}
}
