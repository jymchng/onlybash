package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/tui"
)

func gfCall(name string, args any) model.ToolCall {
	raw, _ := json.Marshal(args)
	return model.ToolCall{Name: name, Arguments: string(raw)}
}

func gfStep(phase string, calls ...model.ToolCall) model.ScriptStep {
	return model.ScriptStep{Phase: phase, ToolCalls: calls}
}

// flowStore is the store of the newest goalFlowServer.
var flowStore *store.Memory

// goalFlowServer is an in-process server with one session, driven by p.
func goalFlowServer(t *testing.T, p model.Provider) (*client.Client, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "m1", DataDir: filepath.Join(home, "data"), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	// The per-user daemon's store: a state file, events in session logs.
	st, err := store.OpenMemoryFileWithSessionLogs(filepath.Join(home, "data", "state.json"), filepath.Join(home, "data", "sessions"), 0)
	if err != nil {
		t.Fatal(err)
	}
	flowStore = st
	s, err := server.New(context.Background(), cfg, server.Options{Version: "test", Provider: p, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx, now := context.Background(), core.Now()
	agent := &core.Agent{ID: "agt_g", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.Store.CreateAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	sess := &core.Session{ID: "ses_goal", AgentID: agent.ID, MachineID: "m1", Status: core.SessionRunning,
		CreatedAt: now, UpdatedAt: now, Version: 1, LeaseExpiry: now.Add(time.Minute)}
	if err := s.Store.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	return client.New(hs.URL), hs.URL, sess.ID
}

// S12: -p --goal-max --output-format json runs to the end with nobody to
// ask, prints one result object and exits 0; the goal-max subcommands read
// and steer the finished run.
func TestGoalFlowPrintJSONAndSubcommands(t *testing.T) {
	script := model.NewScript(
		gfStep("decide_goals", gfCall("finalize_goals", map[string]any{"goals": []string{"first", "second"}})),
		gfStep("implement_goal", gfCall("goal_implemented", map[string]any{"summary": "a", "files": []string{"a.go"}})),
		gfStep("verify_goal", gfCall("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})),
		gfStep("implement_goal", gfCall("goal_implemented", map[string]any{"summary": "b", "files": []string{"b.go"}})),
		gfStep("verify_goal", gfCall("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})),
		gfStep("summarize", gfCall("complete_workflow", map[string]any{"summary": "both done", "files": []string{"a.go", "b.go"}})),
	)
	c, url, sid := goalFlowServer(t, script)
	var out, errb bytes.Buffer
	req := client.StartWorkflowRequest{Intent: "two things", SkipClarify: true, Settings: map[string]string{"goal_flow_headless": "true"}}
	code := runGoalFlowPrint(context.Background(), c, sid, false, req, "json", false, &out, &errb)
	if code != exitOK {
		t.Fatalf("exit %d: %s %s", code, out.String(), errb.String())
	}
	var res goalFlowResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("result %q: %v", out.String(), err)
	}
	if res.Type != "result" || res.Subtype != "goal_flow" || res.State != "completed" || res.IsError || res.Summary != "both done" ||
		len(res.Goals) != 2 || res.Goals[0].Status != "verified" || len(res.FilesAffected) != 2 || res.SessionID != sid {
		t.Fatalf("result %+v", res)
	}

	cli := func(args ...string) (int, string, string) {
		return run(append(args, "--server", url)...)
	}
	if code, o, e := cli("goal-max", "list"); code != 0 || !strings.Contains(o, res.RunID) || !strings.Contains(o, "done") {
		t.Fatalf("list %d %q %q", code, o, e)
	}
	if code, o, e := cli("goal-max", "show", res.RunID); code != 0 || !strings.Contains(o, "summary: both done") || !strings.Contains(o, " 2. [verified] second") {
		t.Fatalf("show %d %q %q", code, o, e)
	}
	if code, o, _ := cli("goal-max", "logs", res.RunID); code != 0 || !strings.Contains(o, "✓ verified: first") {
		t.Fatalf("logs %d %q", code, o)
	}
	if code, _, e := cli("goal-max", "skip", res.RunID, "9"); code != exitError || !strings.Contains(e, "no goal 9") {
		t.Fatalf("skip out of range %d %q", code, e)
	}
	if code, _, e := cli("goal-max", "frobnicate"); code != exitUsage || !strings.Contains(e, "unknown command") {
		t.Fatalf("unknown %d %q", code, e)
	}
}

// A phase that gives up is answered "Stop": the run fails and print mode
// exits 1 with an error result.
func TestGoalFlowPrintGiveUpExitsOne(t *testing.T) {
	c, _, sid := goalFlowServer(t, model.NewScript()) // every turn idles

	var out, errb bytes.Buffer
	req := client.StartWorkflowRequest{Intent: "impossible", SkipClarify: true, Settings: map[string]string{"goal_flow_headless": "true"}}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	code := runGoalFlowPrint(ctx, c, sid, false, req, "text", false, &out, &errb)
	if code != exitError {
		t.Fatalf("exit %d: %q %q", code, out.String(), errb.String())
	}
	if !strings.Contains(errb.String(), "gave up") {
		t.Fatalf("progress %q", errb.String())
	}
}

// S62-12: -p --goal-max names the shells it leaves running as plain -p does:
// one line on stderr in text mode, background_shells in the JSON result, and
// nothing without one.
func TestGoalFlowPrintReportsRunningShells(t *testing.T) {
	for _, tc := range []struct {
		format string
		shell  bool
	}{{"text", true}, {"text", false}, {"json", true}, {"json", false}, {"stream-json", true}, {"stream-json", false}} {
		t.Run(fmt.Sprintf("%s, shell %v", tc.format, tc.shell), func(t *testing.T) {
			steps := []model.ScriptStep{
				gfStep("implement_goal", gfCall("goal_implemented", map[string]any{"summary": "a", "files": []string{"a.go"}})),
				gfStep("verify_goal", gfCall("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})),
				gfStep("summarize", gfCall("complete_workflow", map[string]any{"summary": "all done", "files": []string{"a.go"}})),
			}
			if tc.shell {
				steps = append([]model.ScriptStep{gfStep("implement_goal", gfCall("bash", map[string]any{"command": "sleep 60", "run_in_background": true}))}, steps...)
			}
			c, _, sid := goalFlowServer(t, model.NewScript(steps...))
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if err := c.SetPermissionMode(ctx, sid, "bypassPermissions"); err != nil {
				t.Fatal(err)
			}
			var out, errb bytes.Buffer
			req := client.StartWorkflowRequest{Intent: "one thing", Goals: []string{"first"}, Settings: map[string]string{"goal_flow_headless": "true"}}
			if code := runGoalFlowPrint(ctx, c, sid, false, req, tc.format, false, &out, &errb); code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out.String(), errb.String())
			}
			shells, err := c.ListShells(ctx, sid)
			if err != nil || (len(shells) == 1) != tc.shell {
				t.Fatalf("shells %+v %v", shells, err)
			}
			wantLine, wantField := "", ""
			if tc.shell {
				wantLine = "1 background shell still running: " + shells[0].ID + " (sleep 60)\n"
				wantField = `[{"id":"` + shells[0].ID + `","command":"sleep 60"}]`
			}
			if tc.format == "text" {
				if out.String() != "all done\n" || !strings.HasSuffix(errb.String(), wantLine) || strings.Contains(errb.String(), "still running") != tc.shell {
					t.Fatalf("stdout %q\nstderr %q, want the end %q", out.String(), errb.String(), wantLine)
				}
				return
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			var res map[string]json.RawMessage
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &res); err != nil {
				t.Fatal(err)
			}
			if _, has := res["background_shells"]; has != tc.shell || string(res["background_shells"]) != wantField || errb.Len() != 0 {
				t.Fatalf("result %s\nstderr %q", lines[len(lines)-1], errb.String())
			}
		})
	}
}

// Card #126: with --no-session-persistence nothing of a -p --goal-max run is
// left when the command returns, however it ended; without it all stays.
func TestGoalFlowPrintNoPersistence(t *testing.T) {
	shell := gfStep("implement_goal", gfCall("bash", map[string]any{"command": "sleep 60", "run_in_background": true}))
	for _, tc := range []struct {
		name   string
		steps  []model.ScriptStep
		keep   bool
		cancel bool
		code   int
	}{
		{"completed", []model.ScriptStep{shell,
			gfStep("implement_goal", gfCall("goal_implemented", map[string]any{"summary": "a", "files": []string{"a.go"}})),
			gfStep("verify_goal", gfCall("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})),
			gfStep("summarize", gfCall("complete_workflow", map[string]any{"summary": "all done", "files": []string{"a.go"}}))}, false, false, exitOK},
		{"failed", []model.ScriptStep{shell}, false, false, exitError},
		{"failed, kept", []model.ScriptStep{shell}, true, false, exitError},
		{"ctrl+c", []model.ScriptStep{shell, {Phase: "implement_goal", Block: true}}, false, true, exitInterrupted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _, sid := goalFlowServer(t, model.NewScript(tc.steps...))
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if err := c.SetPermissionMode(ctx, sid, "bypassPermissions"); err != nil {
				t.Fatal(err)
			}
			var shells []client.Shell
			watched := make(chan struct{})
			go func() { // ctrl+c once the shell runs
				defer close(watched)
				for ctx.Err() == nil && len(shells) == 0 {
					shells, _ = c.ListShells(ctx, sid)
					time.Sleep(5 * time.Millisecond)
				}
				if tc.cancel {
					cancel()
				}
			}()
			req := client.StartWorkflowRequest{Intent: "one thing", Goals: []string{"first"}, Settings: map[string]string{"goal_flow_headless": "true"}}
			if !tc.keep {
				req.Settings["no_session_persistence"] = "true"
			}
			var out, errb bytes.Buffer
			if code := runGoalFlowPrint(ctx, c, sid, false, req, "text", false, &out, &errb); code != tc.code {
				t.Fatalf("exit %d: %s %s", code, out.String(), errb.String())
			}
			<-watched
			bg := context.Background()
			_, serr := c.GetSession(bg, sid)
			tasks, _ := c.ListTasks(bg, map[string]string{"session_id": sid})
			runs, _ := c.ListWorkflowRuns(bg, "", "")
			_, derr := os.Stat(filepath.Join(os.Getenv("HOME"), "data", "sessions", sid))
			if len(shells) != 1 {
				t.Fatalf("shells %+v", shells)
			}
			sh, err := c.GetShell(bg, shells[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			got := fmt.Sprintf("session %v, tasks %v, runs %v, folder %v, shell running %v", serr == nil, len(tasks) > 0, len(runs) > 0, derr == nil, sh.State == "running")
			want := fmt.Sprintf("session %[1]v, tasks %[1]v, runs %[1]v, folder %[1]v, shell running %[1]v", tc.keep)
			if got != want || strings.Contains(errb.String(), "still running") != tc.keep {
				t.Fatalf("left behind: %s\nwant: %s\nstderr %q", got, want, errb.String())
			}
		})
	}
}

// A run that does not start takes the session made for it along, never one
// that was there before.
func TestGoalFlowPrintNoPersistenceStartFails(t *testing.T) {
	for _, fresh := range []bool{true, false} {
		c, _, sid := goalFlowServer(t, model.NewScript())
		req := client.StartWorkflowRequest{Workflow: "no_such", Intent: "x", Settings: map[string]string{"no_session_persistence": "true"}}
		var out, errb bytes.Buffer
		if code := runGoalFlowPrint(context.Background(), c, sid, fresh, req, "text", false, &out, &errb); code != exitError {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
		if _, err := c.GetSession(context.Background(), sid); client.IsNotFound(err) != fresh {
			t.Fatalf("fresh %v: session: %v; stderr %q", fresh, err, errb.String())
		}
	}
}

// seenProvider remembers whether a request carried text.
type seenProvider struct {
	model.Provider
	text string
	seen atomic.Bool
}

func (p *seenProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	raw, _ := json.Marshal(req.Messages)
	if strings.Contains(string(raw), p.text) {
		p.seen.Store(true)
	}
	return p.Provider.Complete(ctx, req)
}

// Card #126: --no-session-persistence never deletes or changes a
// conversation that was there before: the run works on a copy of it.
func TestNoPersistenceKeepsExistingSession(t *testing.T) {
	for name, args := range map[string][]string{
		"resume":             {"--resume", "ses_goal", "again"},
		"continue":           {"--continue", "again"},
		"resume, goal-max":   {"--resume", "ses_goal", "--goal-max", "again"},
		"continue, goal-max": {"--continue", "--goal-max", "again"},
	} {
		t.Run(name, func(t *testing.T) {
			p := &seenProvider{Provider: model.NewScript(), text: "the first turn"}
			c, url, sid := goalFlowServer(t, p)
			ctx := context.Background()
			ws, _ := os.Getwd()
			ref, err := c.SubmitTask(ctx, "agt_g", client.TaskSubmit{SessionID: sid, Input: p.text, Metadata: map[string]string{"project_dir": ws}}, "")
			if err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				if tk, err := c.GetTask(ctx, ref.TaskID); err == nil && tk.State.Terminal() {
					break
				} else if time.Now().After(deadline) {
					t.Fatal("the first turn did not end")
				}
			}
			time.Sleep(100 * time.Millisecond) // its last event
			if err := c.SetSessionModel(ctx, sid, "fake-2", "fake"); err != nil {
				t.Fatal(err)
			}
			state := func() string {
				t.Helper()
				sess, err := c.GetSession(ctx, sid)
				if err != nil {
					t.Fatalf("the session is gone: %v", err)
				}
				tr, err := c.Transcript(ctx, sid)
				if err != nil {
					t.Fatal(err)
				}
				tasks, terr := c.ListTasks(ctx, map[string]string{"session_id": sid})
				evs, eerr := c.Events(ctx, ref.TaskID, 0)
				if terr != nil || eerr != nil || len(evs) == 0 {
					t.Fatal(terr, eerr, len(evs))
				}
				raw, _ := json.Marshal([]any{sess.Status, sess.Model, sess.Version, sess.UpdatedAt, tr, tasks, evs})
				return string(raw)
			}
			before := state()
			p.seen.Store(false)
			for range 2 { // the first leaves nothing the second would continue
				if code, o, e := run(append([]string{"-p", "--server", url, "--no-session-persistence"}, args...)...); code == exitUsage || strings.Contains(e, "not found") {
					t.Fatalf("exit %d: %q %q", code, o, e)
				}
				for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
					all, err := c.ListSessions(ctx, nil)
					if err == nil && len(all) <= 1 {
						break
					} else if time.Now().After(deadline) {
						t.Fatalf("sessions left: %+v %v", all, err)
					}
				}
				if after := state(); after != before {
					t.Fatalf("the session changed\nbefore %s\nafter  %s", before, after)
				}
			}
			if !p.seen.Load() {
				t.Fatal("the run did not have the conversation")
			}
		})
	}
	// An id in use is refused, and its session stays.
	const id = "0b6f7c1e-3f0a-4c55-9d0e-1c2d3e4f5a6b"
	c, url, _ := goalFlowServer(t, model.NewScript())
	if code, o, e := run("-p", "--server", url, "--agent", "agt_g", "--session-id", id, "one"); code != exitOK {
		t.Fatalf("exit %d: %q %q", code, o, e)
	}
	// --resume takes the id, as --session-id did.
	if code, o, e := run("-p", "--server", url, "-r", id, "again"); code != exitOK || strings.Contains(e, "title") {
		t.Fatalf("exit %d: %q %q", code, o, e)
	}
	for _, extra := range [][]string{{"two"}, {"--goal-max", "two"}} {
		if code, _, e := run(append([]string{"-p", "--server", url, "--agent", "agt_g", "--no-session-persistence", "--session-id", id}, extra...)...); code == exitOK || !strings.Contains(e, "already in use") {
			t.Fatalf("exit %d: %q", code, e)
		}
		if _, err := c.GetSession(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
}

// pipeStdin makes a pipe the process's standard input for the test.
func pipeStdin(t *testing.T) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; _ = w.Close(); _ = r.Close() })
	return w
}

func userLine(text string) string {
	return `{"type":"user","message":{"role":"user","content":"` + text + `"}}` + "\n"
}

// Card #126: every message of a stream-json run continues the conversation,
// and the session goes with the last one, not the first.
func TestNoPersistenceStreamInput(t *testing.T) {
	const id = "0b6f7c1e-3f0a-4c55-9d0e-1c2d3e4f5a6b"
	for name, args := range map[string][]string{"fresh": {"--agent", "agt_g"}, "resume": {"--resume", "ses_goal"}, "session id": {"--agent", "agt_g", "--session-id", id}} {
		t.Run(name, func(t *testing.T) {
			script := model.NewScript(
				model.ScriptStep{Text: "earlier answer"},
				model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("task", map[string]any{"agent_id": "explorer", "input": "look around", "isolation": "none"})}})
			c, url, sid := goalFlowServer(t, script)
			ctx := context.Background()
			ref, err := c.SubmitTask(ctx, "agt_g", client.TaskSubmit{SessionID: sid, Input: "the earlier turn"}, "")
			if err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				if tk, err := c.GetTask(ctx, ref.TaskID); err == nil && tk.State.Terminal() {
					break
				} else if time.Now().After(deadline) {
					t.Fatal("the earlier turn did not end")
				}
			}
			before, err := c.Transcript(ctx, sid)
			if err != nil {
				t.Fatal(err)
			}
			w := pipeStdin(t)
			_, _ = w.WriteString(userLine("message one") + userLine("message two"))
			_ = w.Close()
			code, out, errb := run(append([]string{"-p", "--server", url, "--no-session-persistence", "--verbose",
				"--input-format", "stream-json", "--output-format", "stream-json"}, args...)...)
			if code != exitOK || strings.Count(out, `"type":"result"`) != 2 {
				t.Fatalf("exit %d: %s %s", code, out, errb)
			}
			reqs := script.Requests()
			last, _ := json.Marshal(reqs[len(reqs)-1].Messages)
			for text, want := range map[string]bool{"message one": true, "message two": true, "the earlier turn": name == "resume"} {
				if strings.Contains(string(last), text) != want {
					t.Errorf("the second turn has %q: %v, want %v", text, !want, want)
				}
			}
			sessions, _ := c.ListSessions(ctx, nil)
			tasks, _ := c.ListTasks(ctx, nil)
			folders, _ := os.ReadDir(filepath.Join(os.Getenv("HOME"), "data", "sessions"))
			if len(sessions) != 1 || len(tasks) != 1 || len(folders) != 1 || sessions[0].ID != sid || folders[0].Name() != sid {
				t.Errorf("left behind: sessions %+v, %d tasks, folders %v", sessions, len(tasks), folders)
			}
			if after, err := c.Transcript(ctx, sid); err != nil || fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("the earlier conversation changed: %v %v", after, err)
			}
		})
	}
}

// Card #132: plain -p with the flag leaves no session, task, event or folder,
// its subagent's neither, and still prints the whole result.
func TestNoPersistencePlainLeavesNothing(t *testing.T) {
	for _, format := range []string{"text", "json", "stream-json"} {
		for _, fails := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, fails %v", format, fails), func(t *testing.T) {
				script := model.NewScript(
					model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("task", map[string]any{"agent_id": "explorer", "input": "look around", "isolation": "none"})}},
					model.ScriptStep{Text: "the answer"}, model.ScriptStep{Text: "the answer"}, model.ScriptStep{Text: "the answer"})
				if fails {
					script = model.NewScript(model.ScriptStep{Err: errors.New("the model broke")})
				}
				c, url, sid := goalFlowServer(t, script)
				args := []string{"-p", "--server", url, "--agent", "agt_g", "--no-session-persistence", "--output-format", format}
				if format == "stream-json" {
					args = append(args, "--verbose")
				}
				code, out, errb := run(append(args, "the prompt")...)
				if want := map[bool]string{false: "the answer", true: "the model broke"}[fails]; (code != exitOK) != fails || !strings.Contains(out+errb, want) {
					t.Fatalf("exit %d: %q %q", code, out, errb)
				}
				nothingLeft(t, c, sid)
				if seen := len(script.Requests()); !fails && seen < 3 {
					t.Fatalf("%d requests: the subagent did not run", seen)
				}
			})
		}
	}
}

// nothingLeft fails if the store or disk holds more than the untouched,
// empty session sid.
func nothingLeft(t *testing.T, c *client.Client, sid string) {
	t.Helper()
	ctx := context.Background()
	sessions, _ := c.ListSessions(ctx, nil)
	tasks, _ := c.ListTasks(ctx, nil)
	folders, _ := os.ReadDir(filepath.Join(os.Getenv("HOME"), "data", "sessions"))
	if len(sessions) != 1 || sessions[0].ID != sid || len(tasks) != 0 || len(folders) != 0 {
		t.Fatalf("left behind: %d sessions, %d tasks, folders %v", len(sessions), len(tasks), folders)
	}
	// Whatever kind of record it would be in: none has the run's text.
	if err := flowStore.Save(); err != nil {
		t.Fatal(err)
	}
	_ = filepath.WalkDir(filepath.Join(os.Getenv("HOME"), "data"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, _ := os.ReadFile(path)
		for _, text := range []string{"the prompt", "the answer", "message one", "look around", "the model broke"} {
			if strings.Contains(string(raw), text) {
				t.Errorf("%s still has %q", path, text)
			}
		}
		return nil
	})
}

// ctrl+c during a message, or while waiting for the next, leaves nothing.
func TestNoPersistenceStreamInputInterrupted(t *testing.T) {
	for _, tc := range []struct{ busy, plain, agent bool }{{true, false, false}, {false, false, false}, {true, true, false}, {true, true, true}} {
		busy := tc.busy
		t.Run(fmt.Sprintf("%+v", tc), func(t *testing.T) {
			steps, requests, running := []model.ScriptStep{{Text: "answer", Block: busy}}, 1, 1
			if tc.agent { // the parent waits for a subagent at work
				steps = []model.ScriptStep{{ToolCalls: []model.ToolCall{gfCall("task", map[string]any{"agent_id": "explorer", "input": "look", "isolation": "none"})}},
					{Block: true}, {Block: true}}
				requests, running = 3, 2
			}
			script := model.NewScript(steps...)
			c, _, sid := goalFlowServer(t, script)
			w := pipeStdin(t) // stays open
			_, _ = w.WriteString(userLine("message one"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opts := tui.Options{Client: c, AgentID: "agt_g", Out: io.Discard, Err: io.Discard, Plain: true, PrintResult: true,
				InputFormat: "stream-json", OutputFormat: "stream-json", NoPersistence: true, Execution: core.DefaultExecutionConfig()}
			if tc.plain {
				opts.InputFormat, opts.OutputFormat, opts.InitialPrompt = "text", "text", "message one"
			}
			done := make(chan error, 1)
			go func() {
				done <- tui.Run(ctx, opts)
			}()
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				tasks, _ := c.ListTasks(context.Background(), nil)
				if len(script.Requests()) == requests && len(tasks) == running && tasks[0].State.Terminal() != busy {
					break
				} else if time.Now().After(deadline) {
					t.Fatalf("the message did not run: %+v", tasks)
				}
			}
			time.Sleep(100 * time.Millisecond)
			cancel()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("ctrl+c did not end the run")
			}
			nothingLeft(t, c, sid)
		})
	}
}

// Flag validation: a prompt beside --goal-max, a goals file without an
// intent, an empty goals file.
func TestGoalFlowFlagValidation(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "goals.txt")
	if err := os.WriteFile(empty, []byte("# only a comment\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(t.TempDir(), "goals.txt")
	if err := os.WriteFile(good, []byte("# plan\none\n\n  two  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		g      goalFlowFlags
		prompt string
		want   string
	}{
		{goalFlowFlags{intent: "x"}, "also a prompt", "ambiguous"},
		{goalFlowFlags{goalsFile: good}, "", "need --goal-max"},
		{goalFlowFlags{intent: "x", goalsFile: empty}, "", "lists no goals"},
		{goalFlowFlags{intent: "x", goalsFile: "/nonexistent/g"}, "", "--goal-max-goals"},
	} {
		if _, err := tc.g.start(tc.prompt); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.g, err, tc.want)
		}
	}
	s, err := (&goalFlowFlags{intent: " ship ", goalsFile: good, skipClarify: true}).start("")
	if err != nil || s.Intent != "ship" || strings.Join(s.Goals, "|") != "one|two" || !s.SkipClarify {
		t.Fatalf("start %+v %v", s, err)
	}
	if s, err := (&goalFlowFlags{}).start("a prompt"); s != nil || err != nil {
		t.Fatal("no flags should start nothing")
	}
	// -p needs no prompt beside a goal: it gets as far as reading the list.
	if _, _, e := run("-p", "--goal-max", "x", "--goal-max-goals", empty); !strings.Contains(e, "lists no goals") {
		t.Fatalf("-p --goal-max without a prompt: %q", e)
	}
	if code, _, e := run("-p", "--goal-max", "x", "a prompt"); code != exitUsage || !strings.Contains(e, "ambiguous") {
		t.Fatalf("root flags: %d %q", code, e)
	}
}

// ONLYBASH_HANDOVER_MAX_WAIT: a duration, 0 for none, 30m otherwise.
func TestHandoverMaxWait(t *testing.T) {
	for v, want := range map[string]time.Duration{"": 30 * time.Minute, "0": 0, "90s": 90 * time.Second, "soon": 30 * time.Minute, "-1m": 30 * time.Minute} {
		t.Setenv("ONLYBASH_HANDOVER_MAX_WAIT", v)
		if got := handoverMaxWait(); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
}

// S64-11: Markdown task lists as goal lists.
func TestTaskListGoals(t *testing.T) {
	type want struct {
		goals       []string
		checks      map[int]string
		done, other int
		err         string
	}
	for name, tc := range map[string]struct {
		in string
		want
	}{
		"kinds, done items and prose": {
			"# Plan\n\nSome prose.\n- [ ] one\n* [ ] two\n+ [ ] three\n- [x] old\n- [X] older\n- a note\n",
			want{goals: []string{"one", "two", "three"}, done: 2, other: 3}},
		"nested open items join the parent": {
			"- [ ] parent\n  more text\n  - [ ] child\n    child text\n    - [ ] grandchild\n  - [x] did\n- [ ] next\n",
			want{goals: []string{"parent\n  more text\n  - child\n    child text\n    - grandchild", "next"}, done: 1}},
		"open under finished is its own goal": {
			"- [x] parent\n  about it\n  - [ ] child\n    - [ ] grandchild\n",
			want{goals: []string{"child\n  - grandchild"}, done: 1, other: 1}},
		"CRLF, BOM and tabs": {
			"\uFEFF- [ ] one\r\n\t- [ ] sub\r\n- [ ] two\r\n",
			want{goals: []string{"one\n  - sub", "two"}}},
		"fences are ignored": {
			"- [ ] real\n```md\n- [ ] fake\n```\n~~~\n```\n- [ ] fake too\n~~~\n- [ ] also real\n",
			want{goals: []string{"real", "also real"}, other: 7}},
		"checks": {
			"- [ ] api (check: `go test ./api && make lint`)\n- [ ] wrapped\n  over lines (check: `make`)\n- [x] old (check: `no`)\n- [ ] says (check: later)\n",
			want{goals: []string{"api", "wrapped\n  over lines", "says (check: later)"}, checks: map[int]string{0: "go test ./api && make lint", 1: "make"}, done: 1}},
		"nested check":      {"- [ ] a\n  - [ ] b (check: `x`)\n", want{err: "line 2: a nested item"}},
		"check alone":       {"- [ ] (check: `x`)\n", want{err: "line 1: the item has a check but no text"}},
		"nothing open":      {"- [x] a\n", want{err: "no open items"}},
		"plain list":        {"- one\n- [link] two\n# c\n  three\n", want{goals: []string{"- one", "- [link] two", "three"}}},
		"task only in code": {"```\n- [ ] x\n```\n", want{goals: []string{"```", "- [ ] x", "```"}}},
	} {
		path := filepath.Join(t.TempDir(), "tasks.md")
		if err := os.WriteFile(path, []byte(tc.in), 0o600); err != nil {
			t.Fatal(err)
		}
		g, err := readGoalsFile(path)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: %v, want %q", name, err, tc.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if fmt.Sprintf("%q", g.goals) != fmt.Sprintf("%q", tc.goals) || g.done != tc.done || g.other != tc.other || len(g.checks) != len(tc.checks) {
			t.Errorf("%s:\n got %q %+v\nwant %q %+v", name, g.goals, g, tc.goals, tc.want)
		}
		for i, c := range tc.checks {
			if g.checks[i].Command != c {
				t.Errorf("%s: check %d %q", name, i, g.checks[i].Command)
			}
		}
		if after, _ := os.ReadFile(path); string(after) != tc.in {
			t.Errorf("%s: the file was written", name)
		}
	}
}

func TestTaskListNoticeShowsCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.md")
	if err := os.WriteFile(path, []byte("- [ ] a (check: `make a`)\n- [ ] b (check: `true \x1b[2K`)\n- [x] c\n# h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	g := goalFlowFlags{intent: "x", goalsFile: path}
	s, err := g.start("")
	if err != nil || len(s.Checks) != 2 {
		t.Fatalf("%+v %v", s, err)
	}
	if want := "goal-max: 2 goals, 2 with checks; skipped 1 done item and 1 other line\n  check for goal 1: make a\n  check for goal 2: \"true \\x1b[2K\"\n"; g.notice != want {
		t.Fatalf("%q", g.notice)
	}
	raw, _ := json.Marshal(startRequest(s, nil))
	if !strings.Contains(string(raw), `"goals":[{"check":{"command":"make a"},"text":"a"}`) {
		t.Fatalf("%s", raw)
	}
}

// S64-12: goal-max check against a server.
func TestGoalMaxCheckCommand(t *testing.T) {
	c, url, sid := goalFlowServer(t, model.NewScript(model.ScriptStep{Phase: "implement_goal", Block: true}))
	ctx := context.Background()
	wr, err := c.StartWorkflow(ctx, sid, client.StartWorkflowRequest{Intent: "x", Goals: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = c.CancelWorkflowRun(ctx, wr.ID) }()
	cli := func(args ...string) (int, string, string) {
		return run(append([]string{"goal-max", "check", "--server", url, wr.ID}, args...)...)
	}
	for _, tc := range []struct {
		args    []string
		command string
		timeout int
	}{
		{[]string{"2", "--", "go test ./a && make lint"}, "go test ./a && make lint", 300},
		{[]string{"2", "--timeout", "60", "--", "go", "test", "./a b", "--json", "-run=it's"}, `go test './a b' --json '-run=it'\''s'`, 60},
		{[]string{"1", "--", "true"}, "true", 300}, // the active goal
	} {
		if code, o, e := cli(tc.args...); code != 0 || !strings.Contains(o, "check_set") {
			t.Fatalf("%q: %d %q %q", tc.args, code, o, e)
		}
		gl, err := c.Goals(ctx, wr.ID)
		if err != nil {
			t.Fatal(err)
		}
		i, _ := strconv.Atoi(tc.args[0])
		if ck := gl.Goals[i-1].Check; ck == nil || ck.Command != tc.command || *ck.TimeoutSeconds != tc.timeout || ck.Source != "person" {
			t.Fatalf("%q: %+v", tc.args, ck)
		}
	}
	if code, o, e := run("goal-max", "show", wr.ID, "--server", url); code != 0 || !strings.Contains(o, "check (person): true · not run yet") {
		t.Fatalf("show %d %q %q", code, o, e)
	}
	for _, bad := range [][]string{{"1"}, {"1", "true"}, {"1", "--"}, {"1", "--clear", "--", "true"}, {"1", "--clear", "--timeout", "5"}, {"x", "--clear"}} {
		if code, _, _ := cli(bad...); code != exitUsage {
			t.Errorf("%q: exit %d", bad, code)
		}
	}
	if code, _, e := cli("1", "--timeout", "0", "--", "true"); code != exitError || !strings.Contains(e, "1 to 1800") {
		t.Fatalf("timeout 0: %d %q", code, e)
	}
	if code, o, e := cli("1", "--clear"); code != 0 || !strings.Contains(o, "check_cleared") {
		t.Fatalf("clear %d %q %q", code, o, e)
	}
	if code, o, _ := cli("1", "--clear"); code != 0 || !strings.Contains(o, "done") {
		t.Fatalf("clear twice %d %q", code, o)
	}
}

func TestGlobalFlagsAfterDoubleDashStay(t *testing.T) {
	got := hoistGlobalFlags([]string{"goal-max", "check", "r", "1", "--json", "--", "x", "--json", "--server", "u"})
	if s := strings.Join(got, " "); s != "goal-max check --json r 1 -- x --json --server u" {
		t.Fatal(s)
	}
}
