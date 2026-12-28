package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// onSkill has the hooks answer for the commands with a word in them.
func onSkill(word string, out hooks.Outcome) *fakeHooks {
	return oneHook("PreSkillShellCommand", hooks.Outcome{}).with(func(r hooks.Request) hooks.Outcome {
		if strings.Contains(string(r.Input), word) {
			return out
		}
		return hooks.Outcome{}
	})
}

func (f *fakeHooks) with(answer func(hooks.Request) hooks.Outcome) *fakeHooks {
	f.on["PreSkillShellCommand"] = answer
	return f
}

// Card #436: a command that a hook refuses never starts, in every mode. The
// skill loads without it, and its other commands run.
func TestRefusedSkillCommandNeverStarts(t *testing.T) {
	for _, mode := range []core.PermissionMode{core.PermBypass, core.PermManual} {
		h := onSkill("RAN", hooks.Outcome{Decision: hooks.Block, Reason: "not here"})
		var notRun []any
		seen := both(t, skillUse{front: "allowed-tools: Bash(touch *), Bash(echo *)", body: "a !`echo fine` b !`touch RAN` c", mode: mode,
			set: func(cfg *runtime.Config) {
				cfg.Hooks = h
				cfg.Events = func(ev core.Event) {
					if ev.Type == "skill.command" && ev.Data["not_run"] != nil {
						notRun = append(notRun, ev.Data["command"], ev.Data["not_run"])
					}
				}
			}})
		if seen.err != "" || seen.ran(t) || seen.text != "a fine b [not run: blocked by hook: not here] c" {
			t.Errorf("%s: ran %v, %q %q", mode, seen.ran(t), seen.text, seen.err)
		}
		if len(notRun) != 4 || notRun[0] != "touch RAN" || notRun[1] != "not here" {
			t.Errorf("%s: told %v", mode, notRun)
		}
	}
}

// One that ends the operation stops the skill before its first command runs.
func TestSkillHookThatStops(t *testing.T) {
	h := onSkill("echo", hooks.Outcome{Stop: true, StopReason: "enough"})
	seen := both(t, skillUse{body: "!`touch RAN` !`echo x`", mode: core.PermBypass, set: func(cfg *runtime.Config) { cfg.Hooks = h }})
	if seen.ran(t) || seen.err != "/probe: Operation stopped by hook: enough" {
		t.Errorf("ran %v, %q", seen.ran(t), seen.err)
	}
}

func TestSkillHookInput(t *testing.T) {
	for by, u := range map[string]skillUse{
		"user":   {scope: skills.ScopeUser},
		"claude": {scope: skills.ScopeProject, byModel: true},
		"admin":  {scope: skills.ScopeManaged},
	} {
		h := onSkill("nothing", hooks.Outcome{})
		u.body, u.args, u.mode = "!`echo $0`", "'a b'", core.PermBypass
		u.set = func(cfg *runtime.Config) { cfg.Hooks, cfg.ProjectTrusted, cfg.NoSkillCommands = h, true, by == "admin" }
		if seen := useSkill(t, u); seen.err != "" || seen.text != "a b" {
			t.Fatalf("%q %q", seen.text, seen.err)
		}
		if len(h.reqs) != 1 {
			t.Fatalf("%d hooks", len(h.reqs))
		}
		r := h.reqs[0]
		var in map[string]string
		if err := json.Unmarshal(r.Input, &in); err != nil || r.Tool != "bash" || in["command"] != "echo 'a b'" || r.ToolCallID == "" || r.ToolCallID == "c1" {
			t.Errorf("%+v %v", r, in)
		}
		source := map[string]string{"user": "userSettings", "claude": "projectSettings", "admin": "policySettings"}[by]
		if by == "admin" {
			by = "user"
		}
		if r.More["command_name"] != "probe" || r.More["command_source"] != source || r.More["invoked_by"] != by || r.PermissionMode != "bypassPermissions" {
			t.Errorf("%s: %v in %s", by, r.More, r.PermissionMode)
		}
	}
}

// Only commands that would run are asked about: not one that the rules deny,
// nor one that is left to the model.
func TestSkillHookComesAfterTheRules(t *testing.T) {
	for name, u := range map[string]skillUse{
		"a deny rule": {mode: core.PermBypass, set: func(cfg *runtime.Config) {
			cfg.Rules = &runtime.PermissionRules{Deny: []string{"Bash(touch *)"}}
		}},
		"auto mode": {mode: core.PermAuto, set: func(*runtime.Config) {}},
		"off":       {mode: core.PermBypass, set: func(cfg *runtime.Config) { cfg.NoSkillCommands = true }},
	} {
		h, set := onSkill("nothing", hooks.Outcome{}), u.set
		u.body, u.recorded = "!`touch "+filepath.ToSlash("/etc/x")+"`", true
		u.set = func(cfg *runtime.Config) { set(cfg); cfg.Hooks = h }
		if seen := useSkill(t, u); len(h.reqs) != 0 || len(seen.given) != 0 {
			t.Errorf("%s: %d hooks, %d commands, %q", name, len(h.reqs), len(seen.given), seen.err)
		}
	}
}

// Each of the skills at the start of a prompt has its commands looked at.
func TestSkillHookSeesStackedSkills(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "SKILL.md"), []byte("---\ndescription: d\n---\n!`touch "+name+"`"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tr := newTestRun(t, done())
	h := onSkill("touch b", hooks.Outcome{Decision: hooks.Block, Reason: "no"})
	tr.cfg.Skills, _ = skills.Discover([]skills.Root{{Dir: root, Scope: skills.ScopeUser}})
	tr.cfg.Hooks, tr.cfg.Prompt, tr.cfg.Task.Metadata, tr.cfg.Execution.PermissionMode = h, "/a /b", map[string]string{"interactive": "true"}, core.PermBypass
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if len(h.reqs) != 2 || h.reqs[1].More["command_name"] != "b" || len(tr.exec.requests) != 1 || !strings.Contains(lastUser(tr.script.requests[0]), "[not run: blocked by hook: no]") {
		t.Errorf("%d hooks, %d commands", len(h.reqs), len(tr.exec.requests))
	}
}
