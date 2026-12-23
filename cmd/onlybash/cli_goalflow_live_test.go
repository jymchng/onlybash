package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/model"
)

// syncBuffer is a stderr a test reads while the run writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// wait waits until the buffer has text.
func (s *syncBuffer) wait(ctx context.Context, t *testing.T, text string) {
	for !strings.Contains(s.String(), text) {
		if ctx.Err() != nil {
			t.Errorf("no %q in %q", text, s.String())
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// liveGoalRun is a one-goal run whose implement phase runs command.
func liveGoalRun(t *testing.T, command string) (*client.Client, string, string, client.StartWorkflowRequest) {
	c, u, sid := goalFlowServer(t, model.NewScript(
		gfStep("implement_goal", gfCall("bash", map[string]any{"command": command})),
		gfStep("implement_goal", gfCall("goal_implemented", map[string]any{"summary": "a", "files": []string{"a.go"}})),
		gfStep("verify_goal", gfCall("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})),
		gfStep("summarize", gfCall("complete_workflow", map[string]any{"summary": "all done", "files": []string{"a.go"}})),
	))
	if err := c.SetPermissionMode(context.Background(), sid, "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	return c, u, sid, client.StartWorkflowRequest{Intent: "one thing", Goals: []string{"first"}, Settings: map[string]string{"goal_flow_headless": "true"}}
}

// Card #175: --verbose shows the commands' lines on stderr with text output
// only; stdout never has them.
func TestGoalFlowPrintLive(t *testing.T) {
	const line = "  ⎿ [implement 1/1] building\n"
	for _, tc := range []struct {
		format  string
		verbose bool
	}{{"text", true}, {"text", false}, {"json", true}, {"stream-json", true}} {
		t.Run(tc.format, func(t *testing.T) {
			c, _, sid, req := liveGoalRun(t, "echo building; sleep 1")
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			var out, errb syncBuffer
			if code := runGoalFlowPrint(ctx, c, sid, false, req, tc.format, tc.verbose, &out, &errb); code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out.String(), errb.String())
			}
			if tc.format == "text" {
				if out.String() != "all done\n" || strings.Contains(errb.String(), line) != tc.verbose {
					t.Fatalf("stdout %q\nstderr %q", out.String(), errb.String())
				}
				// Without the live lines the progress is what it always was.
				rest := strings.ReplaceAll(errb.String(), line, "")
				if strings.Contains(rest, "⎿") || !strings.Contains(rest, "◆ goal-max · implement goal · first\n") {
					t.Fatalf("stderr %q", errb.String())
				}
				return
			}
			if errb.String() != "" || strings.Contains(out.String(), "tool.output") {
				t.Fatalf("stdout %s\nstderr %q", out.String(), errb.String())
			}
			for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
				if !json.Valid([]byte(l)) {
					t.Fatalf("not JSON: %q", l)
				}
			}
		})
	}
}

// Ctrl+C in the middle of a command: the run is cancelled, 130, and no live
// line follows the last word.
func TestGoalFlowPrintLiveInterrupted(t *testing.T) {
	c, _, sid, req := liveGoalRun(t, "while :; do echo tick; sleep 0.1; done")
	limit, stop := context.WithTimeout(context.Background(), 60*time.Second)
	defer stop()
	ctx, interrupt := context.WithCancel(limit)
	var out, errb syncBuffer
	go func() {
		errb.wait(limit, t, "[implement 1/1] tick")
		interrupt()
	}()
	if code := runGoalFlowPrint(ctx, c, sid, false, req, "text", true, &out, &errb); code != exitInterrupted {
		t.Fatalf("exit %d: %q %q", code, out.String(), errb.String())
	}
	runs, err := c.ListWorkflowRuns(limit, sid, "")
	if err != nil || len(runs) != 1 || runs[0].State != "cancelled" {
		t.Fatalf("runs %+v %v", runs, err)
	}
	if out.String() != "" || !strings.Contains(errb.String(), "goal-max interrupted; the run was cancelled\n") ||
		strings.Contains(errb.String()[strings.Index(errb.String(), "interrupted"):], "tick") {
		t.Fatalf("stdout %q\nstderr %q", out.String(), errb.String())
	}
}

// A lost connection is said and picked up again, live lines too.
func TestGoalFlowPrintReconnects(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	_, daemon, sid, req := liveGoalRun(t, "while [ ! -e '"+filepath.ToSlash(gate)+"' ]; do echo before; sleep 0.2; done; "+
		"i=0; while [ $i -lt 25 ]; do i=$((i+1)); echo after $i; sleep 0.2; done")
	target, err := url.Parse(daemon)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) }
	var down atomic.Bool
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			panic(http.ErrAbortHandler)
		}
		proxy.ServeHTTP(w, r)
	}))
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out, errb syncBuffer
	go func() {
		errb.wait(ctx, t, "[implement 1/1] before")
		down.Store(true)
		hs.CloseClientConnections()
		errb.wait(ctx, t, "lost the connection to the daemon; reconnecting…\n")
		down.Store(false)
		up := time.Now()
		errb.wait(ctx, t, "connected to the daemon again\n")
		if took := time.Since(up); took > 15*time.Second { // not at the end of a long poll
			t.Errorf("said after %v", took)
		}
		if err := os.WriteFile(gate, nil, 0o600); err != nil {
			t.Error(err)
		}
	}()
	code := runGoalFlowPrint(ctx, client.New(hs.URL), sid, false, req, "text", true, &out, &errb)
	if code != exitOK || out.String() != "all done\n" || !strings.Contains(errb.String(), "[implement 1/1] after") ||
		strings.Count(errb.String(), "lost the connection") != 1 || strings.Count(errb.String(), "◆ goal-max · implement goal") != 1 {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out.String(), errb.String())
	}
}

// It does not wait for ever, and a refusal is no lost connection.
func TestGoalFlowRetryEnds(t *testing.T) {
	old := goalFlowRetryWindow
	goalFlowRetryWindow = 0
	t.Cleanup(func() { goalFlowRetryWindow = old })
	var said []string
	say := func(s string) { said = append(said, s) }
	gone := errors.New("connection refused")
	if err := goalFlowRetry(context.Background(), say, func() error { return gone }); !errors.Is(err, gone) || len(said) != 1 {
		t.Fatalf("%v, said %q", err, said)
	}
	said = nil
	refused := &client.APIError{Status: 404, Code: "not_found"}
	if err := goalFlowRetry(context.Background(), say, func() error { return refused }); err != error(refused) || len(said) != 0 {
		t.Fatalf("%v, said %q", err, said)
	}
}
