package server

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func taskEvents(t *testing.T, srv *Server, id, typ string) []*core.Event {
	t.Helper()
	evs, err := srv.Store.ListEvents(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []*core.Event
	for _, e := range evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// S60-10: a limit set on the agent is reported once and fails nothing; the
// server's own defaults are not reported.
func TestUnenforcedLimitsAreReportedOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(*core.SandboxConfig)
		want []string
	}{
		"defaults": {set: func(*core.SandboxConfig) {}},
		"limits": {
			set:  func(s *core.SandboxConfig) { s.MemoryLimit, s.PidsLimit = "512m", 64 },
			want: []string{"memory_limit", "512m", "pids_limit", "64"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, exec := executorHarness(t, []model.FakeTurn{{Text: "done"}})
			srv.Config.SandboxCPUs, srv.Config.SandboxMemory = "2", "2g"
			agent, task := seedAgentAndTask(t, srv, "hi")
			tc.set(&agent.Sandbox)
			if err := srv.Store.UpdateAgent(context.Background(), agent, agent.Version); err != nil {
				t.Fatal(err)
			}
			if err := exec.Run(context.Background(), task.ID); err != nil {
				t.Fatal(err)
			}
			if got := waitTask(t, srv, task.ID); got.State != core.TaskCompleted {
				t.Fatalf("state %s: %s", got.State, got.Error)
			}
			exec.flushEvents(task.ID)
			evs := taskEvents(t, srv, task.ID, "sandbox.unenforced")
			if len(tc.want) == 0 {
				if len(evs) != 0 {
					t.Fatalf("defaults were reported: %+v", evs[0].Data)
				}
				return
			}
			if len(evs) != 1 {
				t.Fatalf("%d events, want 1", len(evs))
			}
			got := toJSON(evs[0].Data)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("event %s lacks %q", got, w)
				}
			}
		})
	}
}

// S60-10: sandboxNetwork: true reaches auto mode's text check, which used to
// read the agent's flag only.
func TestSandboxNetworkReachesAutoModeCheck(t *testing.T) {
	for _, network := range []bool{false, true} {
		srv, exec := executorHarness(t, []model.FakeTurn{
			{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"echo ran; true || curl http://127.0.0.1:1"}`}}},
			{Text: "done"},
		})
		srv.Config.SandboxNet = network
		// Without an answer from the judge the fixed check decides.
		srv.Provider.(*model.Fake).Judge = func(model.Request) (*model.Response, error) { return answer("?"), nil }
		_, task := seedAgentAndTask(t, srv, "hi")
		task.Metadata = map[string]string{NoApprovalQueueKey: "true"} // refuse, do not queue
		if err := srv.Store.UpdateTask(context.Background(), task, task.Version); err != nil {
			t.Fatal(err)
		}
		if err := exec.Run(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		waitTask(t, srv, task.ID)
		exec.flushEvents(task.ID)
		evs := taskEvents(t, srv, task.ID, "tool.end")
		if len(evs) != 1 {
			t.Fatalf("%d tool.end events", len(evs))
		}
		blocked := strings.Contains(toJSON(evs[0].Data), "Auto mode blocked")
		if blocked == network {
			t.Errorf("sandboxNetwork %t: blocked = %t: %s", network, blocked, toJSON(evs[0].Data))
		}
	}
}

// Card #415: a model may lift the default only. Where somebody turned the
// network off, auto mode refuses programs for it without asking the judge.
func TestTheJudgeKeepsATurnedOffNetwork(t *testing.T) {
	const off = `{"sandboxNetwork":false}`
	for name, c := range map[string]struct {
		user, managed, flag, env string
		agent, runs              bool
	}{
		"nobody said anything":   {runs: true},
		"user settings":          {user: off},
		"managed settings":       {managed: off},
		"--settings":             {flag: off},
		"the environment":        {env: "false"},
		"--settings, not agent":  {flag: off, agent: true},
		"agent, not the default": {agent: true, runs: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("ONLYBASH_HOME", filepath.Join(home, "ob"))
			t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed", "settings.json"))
			t.Setenv("ONLYBASH_SANDBOX_NETWORK", c.env)
			if c.user != "" {
				writeSettings(t, filepath.Join(home, "ob"), c.user)
			}
			if c.managed != "" {
				writeSettings(t, filepath.Join(home, "managed"), c.managed)
			}
			srv, exec := executorHarness(t, []model.FakeTurn{
				{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"echo ran; true || curl http://127.0.0.1:1"}`}}},
				{Text: "done"},
			})
			srv.ext.localProjects = true // as a person's daemon; a shared one takes less from --settings
			asked := 0
			srv.Provider.(*model.Fake).Judge = func(model.Request) (*model.Response, error) { asked++; return model.JudgeAllows() }
			agent, task := seedAgentAndTask(t, srv, "hi")
			if c.agent {
				agent.Sandbox.Network = true
				if err := srv.Store.UpdateAgent(context.Background(), agent, agent.Version); err != nil {
					t.Fatal(err)
				}
			}
			task.Metadata = map[string]string{NoApprovalQueueKey: "true"}
			if c.flag != "" {
				task.Metadata[flagKey] = c.flag
			}
			if err := srv.Store.UpdateTask(context.Background(), task, task.Version); err != nil {
				t.Fatal(err)
			}
			if err := exec.Run(context.Background(), task.ID); err != nil {
				t.Fatal(err)
			}
			if got := waitTask(t, srv, task.ID); got.State != core.TaskCompleted {
				t.Fatalf("state %s: %s", got.State, got.Error)
			}
			exec.flushEvents(task.ID)
			evs := taskEvents(t, srv, task.ID, "tool.end")
			if len(evs) != 1 {
				t.Fatalf("%d tool.end events", len(evs))
			}
			if ran := !strings.Contains(toJSON(evs[0].Data), "Auto mode blocked"); ran != c.runs || asked > 0 != c.runs {
				t.Errorf("ran %v, the judge was asked %d times: %s", ran, asked, toJSON(evs[0].Data))
			}
		})
	}
}
