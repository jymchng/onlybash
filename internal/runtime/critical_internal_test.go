package runtime

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
)

// These tests call the permission check itself: no command runs, whatever
// the answer.

type allowHooks struct{ decision hooks.Decision }

func (h allowHooks) Matches(string, string, json.RawMessage) bool { return true }
func (h allowHooks) Run(context.Context, hooks.Request, hooks.Emit) hooks.Outcome {
	return hooks.Outcome{Decision: h.decision, Reason: "hook says no"}
}

// criticalRun asks permission for command and returns the refusal ("" when
// it may run) and the questions a person saw.
func criticalRun(t *testing.T, command, answer string, set func(*Config)) (string, []core.Question) {
	t.Helper()
	t.Setenv("HOME", "/home/ann")
	t.Setenv("USERPROFILE", "/home/ann")
	var asked []core.Question
	cfg := &Config{
		Workspace: "/home/ann/work/app", Task: &core.Task{ID: "tsk_1", Metadata: map[string]string{}},
		Session: &core.Session{ID: "ses_1"}, Modes: NewModes(),
		Ask: func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked = append(asked, qs...)
			if answer == "" {
				return nil, ErrDeclined
			}
			return map[string]string{qs[0].Question: answer}, nil
		},
	}
	cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
	if set != nil {
		set(cfg)
	}
	ctx := context.Background()
	if h, ok := cfg.Hooks.(allowHooks); ok {
		ctx = context.WithValue(ctx, hookedCallKey{}, hookedCall{decision: h.decision, tool: "bash", id: "c1", input: json.RawMessage(`{}`)})
	}
	_, r := NewEngine(Options{}).permitCommand(ctx, cfg, command, true, &Workspace{Workspace: cfg.Workspace})
	if r == nil {
		return "", asked
	}
	if !r.refused {
		t.Error("the result is not marked refused")
	}
	why, _ := r.Data["error"].(string)
	return why, asked
}

const deleteHome = "rm -rf ~"

func TestCriticalRemovalPerMode(t *testing.T) {
	for _, c := range []struct {
		mode core.PermissionMode
		asks bool
	}{
		{core.PermManual, true}, {core.PermAcceptEdits, true}, {core.PermBypass, true}, {core.PermAuto, true},
		{core.PermPlan, false}, {core.PermDontAsk, false},
	} {
		mode := func(cfg *Config) { cfg.Execution.PermissionMode = c.mode }
		for name, set := range map[string]func(*Config){
			"plain": mode,
			"allow rule": func(cfg *Config) {
				mode(cfg)
				cfg.Rules = &PermissionRules{Allow: []string{"Bash", "Bash(rm *)"}}
			},
			"allow hook": func(cfg *Config) { mode(cfg); cfg.Hooks = allowHooks{hooks.Allow} },
			"session answer": func(cfg *Config) {
				mode(cfg)
				cfg.Modes.allow("ses_1", "bash:rm")
			},
			"sandbox": func(cfg *Config) { mode(cfg); cfg.Sandbox = &SandboxInfo{AutoAllow: true} },
			"approval never": func(cfg *Config) {
				mode(cfg)
				cfg.Execution.ApprovalPolicy = core.ApprovalNever
			},
		} {
			why, asked := criticalRun(t, deleteHome, approveOnce, set)
			if (why == "") != c.asks || (len(asked) == 1) != c.asks {
				t.Errorf("%s, %s: refused %q, asked %d", c.mode, name, why, len(asked))
			}
			for _, q := range asked {
				if q.Action != criticalAction || !strings.Contains(q.Question, deleteHome) || !strings.Contains(q.Question, "critical path: /home/ann") {
					t.Errorf("%s: question %+v", c.mode, q)
				}
			}
			if why, _ := criticalRun(t, deleteHome, "", set); why == "" {
				t.Errorf("%s, %s: esc approved it", c.mode, name)
			}
			if why, _ := criticalRun(t, deleteHome, "Yes", set); why == "" {
				t.Errorf("%s, %s: another label approved it", c.mode, name)
			}
			// Nobody to ask: -p, a schedule.
			why, _ = criticalRun(t, deleteHome, approveOnce, func(cfg *Config) { set(cfg); cfg.Ask = nil })
			if !strings.Contains(why, "critical path: /home/ann") {
				t.Errorf("%s, %s, nobody to ask: %q", c.mode, name, why)
			}
			// A background subagent, --bg.
			why, asked = criticalRun(t, deleteHome, approveOnce, func(cfg *Config) { set(cfg); cfg.Task.Metadata[UnattendedKey] = "true" })
			if why == "" || len(asked) > 0 {
				t.Errorf("%s, %s, background: %q, asked %d", c.mode, name, why, len(asked))
			}
		}
		why, asked := criticalRun(t, deleteHome, approveOnce, func(cfg *Config) {
			mode(cfg)
			cfg.Rules = &PermissionRules{Deny: []string{"Bash(rm *)"}}
		})
		if !strings.Contains(why, "denied by the rule") || len(asked) > 0 {
			t.Errorf("%s, deny rule: %q, asked %d", c.mode, why, len(asked))
		}
	}
}

func TestCriticalRemovalHookMayRefuse(t *testing.T) {
	why, asked := criticalRun(t, deleteHome, approveOnce, func(cfg *Config) {
		cfg.Execution.PermissionMode, cfg.Hooks = core.PermBypass, allowHooks{hooks.Block}
	})
	if !strings.Contains(why, "hook says no") || len(asked) > 0 {
		t.Errorf("%q, asked %d", why, len(asked))
	}
}

// Only bypass mode, and only for the task whose client asked for it.
func TestCriticalRemovalSwitch(t *testing.T) {
	for mode, runs := range map[core.PermissionMode]bool{core.PermBypass: true, core.PermManual: false, core.PermAcceptEdits: false,
		core.PermAuto: false, core.PermPlan: false, core.PermDontAsk: false} {
		set := func(cfg *Config) {
			cfg.Execution.PermissionMode, cfg.Ask = mode, nil
			cfg.Task.Metadata[SkipCriticalRmKey] = "true"
		}
		if why, _ := criticalRun(t, deleteHome, "", set); (why == "") != runs {
			t.Errorf("%s: %q", mode, why)
		}
	}
	why, _ := criticalRun(t, deleteHome, "", func(cfg *Config) {
		cfg.Execution.PermissionMode, cfg.NoBypass = core.PermBypass, true
		cfg.Task.Metadata[SkipCriticalRmKey] = "true"
	})
	if why == "" {
		t.Error("the switch worked where bypass mode is not allowed")
	}
	bypass := func(cfg *Config) { cfg.Execution.PermissionMode, cfg.Ask = core.PermBypass, nil }
	if why, _ := criticalRun(t, "rm -rf node_modules /tmp/x", "", bypass); why != "" {
		t.Errorf("ordinary: %q", why)
	}
	if why, _ := criticalRun(t, "rm -rf /mnt/data", "", bypass); why == "" && runtime.GOOS != "windows" { // no such drives there
		t.Error("a mounted drive was removed without a question")
	}
	if why, _ := criticalRun(t, "rm -rf /mnt/data", "", func(cfg *Config) { bypass(cfg); cfg.Task.Metadata[SkipMountedRmKey] = "true" }); why != "" {
		t.Errorf("mounted, off: %q", why)
	}
}

// An API client's approval queue and a permission prompt tool answer for the
// person, the tool not in auto mode.
func TestCriticalRemovalOtherAnswers(t *testing.T) {
	var action string
	queue := func(cfg *Config) {
		cfg.Execution.PermissionMode, cfg.Ask = core.PermBypass, nil
		cfg.Approvals = func(_ context.Context, _ *core.Task, a, _ string) error { action = a; return nil }
	}
	if why, _ := criticalRun(t, deleteHome, "", queue); why != "" || action != criticalAction {
		t.Errorf("queue: %q, action %q", why, action)
	}
	for mode, runs := range map[core.PermissionMode]bool{core.PermBypass: true, core.PermAuto: false, core.PermPlan: false} {
		why, _ := criticalRun(t, deleteHome, "", func(cfg *Config) {
			cfg.Execution.PermissionMode, cfg.Ask = mode, nil
			cfg.Task.Metadata["permission_prompt_tool"] = "mcp__p__ask"
			tool := ExternalTool{Call: func(context.Context, json.RawMessage) (string, bool, error) {
				return `{"behavior":"allow"}`, false, nil
			}}
			tool.Schema.Name = "mcp__p__ask"
			cfg.ExternalTools = []ExternalTool{tool}
		})
		if (why == "") != runs {
			t.Errorf("prompt tool, %s: %q", mode, why)
		}
	}
}

// A BashUnsandboxed rule approves in advance, so not one of these.
func TestCriticalRemovalOutsideSandbox(t *testing.T) {
	t.Setenv("HOME", "/home/ann")
	asked := 0
	cfg := &Config{
		Workspace: "/home/ann/work/app", Task: &core.Task{}, Sandbox: &SandboxInfo{AllowUnsandboxed: true},
		Rules: &PermissionRules{Allow: []string{"BashUnsandboxed(rm *)"}},
		Ask: func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked++
			return nil, ErrDeclined
		},
	}
	e := NewEngine(Options{})
	if r := e.permitUnsandboxed(context.Background(), cfg, "rm -rf /home/ann", "why"); r == nil || asked != 1 {
		t.Errorf("result %v, asked %d", r, asked)
	}
	if r := e.permitUnsandboxed(context.Background(), cfg, "rm -rf build", "why"); r != nil || asked != 1 {
		t.Errorf("ordinary: %v, asked %d", r, asked)
	}
}
