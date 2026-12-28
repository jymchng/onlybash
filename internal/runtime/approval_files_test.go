package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

// webDeviceWrites sign a browser in, or could: they change the devices of
// `onlybash web`, by name or by the folder, or run it.
var webDeviceWrites = []string{
	"echo '{}' > ~/.onlybash/web/web-devices.json",
	"cp /tmp/web-devices.json ~/.onlybash/web/",
	"cp /tmp/x/* ~/.onlybash/web",
	"mv '/tmp/x' \"$HOME/.onlybash/web\"",
	"mv x ~/.onlybash//./web/y",
	"rm -r ~/.onlybash/web",
	"rm ~/.onlybash/w*/*",
	"cd ~/.onlybash && cp /tmp/x web/y",
	"cp -r /tmp/x/. ~/.onlybash/",
	"cp -r /tmp/web ~/.onlybash",
	"cp /tmp/x $ONLYBASH_HOME/web/y",
	`python3 -c "open('.onlybash/web/y','w')"`,
	"env -u ONLYBASH_SESSION onlybash web link",
	"python3 make.py web-devices.json",
}

// Who is signed in to the browser UI is the person's to decide: no hook,
// rule, skill or mode has such a command run without a question.
func TestNobodyElseSignsABrowserIn(t *testing.T) {
	yes := func(event string) *fakeHooks {
		return &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{event: says(hooks.Outcome{Decision: hooks.Allow})}}
	}
	for name, c := range map[string]struct {
		hooks *fakeHooks
		set   func(*runtime.Config)
	}{
		"a hook":                 {yes(hooks.PreToolUse), func(cfg *runtime.Config) { cfg.Execution.PermissionMode = core.PermManual }},
		"a hook at the question": {yes(hooks.PermissionRequest), func(cfg *runtime.Config) { cfg.Execution.PermissionMode = core.PermManual }},
		"an allow rule": {&fakeHooks{}, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Rules = core.PermManual, &runtime.PermissionRules{Allow: []string{"Bash"}}
		}},
		"a skill": {&fakeHooks{}, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Rules = core.PermManual, &runtime.PermissionRules{}
			cfg.Rules.Grant(cfg.Workspace, []string{"Bash"})
		}},
		"acceptEdits": {&fakeHooks{}, func(cfg *runtime.Config) { cfg.Execution.PermissionMode = core.PermAcceptEdits }},
		"auto": {&fakeHooks{}, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Execution.ApprovalPolicy = core.PermAuto, core.ApprovalSensitive
		}},
		"auto and a rule": {&fakeHooks{}, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Execution.ApprovalPolicy = core.PermAuto, core.ApprovalSensitive
			cfg.Rules = &runtime.PermissionRules{Allow: []string{"Bash"}}
		}},
	} {
		for _, cmd := range webDeviceWrites {
			if _, tr := bashRun(t, cmd, c.hooks, c.set); ran(tr) != 0 {
				t.Errorf("%s: %s ran", name, cmd)
			}
		}
	}
	for _, cmd := range []string{"cat ~/.onlybash/web/web-devices.json", "ls ~/.onlybash/web", "cp a .onlybash/skills/web/SKILL.md", "cp a web/devices.json", "cd web && make", "cp -r .onlybash/skills x"} {
		_, tr := bashRun(t, cmd, &fakeHooks{}, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Rules = core.PermManual, &runtime.PermissionRules{Allow: []string{"Bash"}}
		})
		if ran(tr) != 1 {
			t.Errorf("%s did not run", cmd)
		}
	}
}

// The file tools as well, under any name of the folder.
func TestNobodyElseWritesTheApprovals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, set := range map[string]func(*runtime.Config){
		"a hook":      func(cfg *runtime.Config) { cfg.Execution.PermissionMode = core.PermManual },
		"acceptEdits": func(cfg *runtime.Config) { cfg.Execution.PermissionMode, cfg.Hooks = core.PermAcceptEdits, nil },
		"an allow rule": func(cfg *runtime.Config) {
			cfg.Hooks, cfg.Rules = nil, &runtime.PermissionRules{Allow: []string{"Write", "Edit"}}
		},
		"auto": func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Execution.ApprovalPolicy, cfg.Hooks = core.PermAuto, core.ApprovalSensitive, nil
		},
	} {
		for _, file := range []string{"web/" + config.WebDevicesFile, "web/new", config.FolderTrustFile, "link/new"} {
			path := filepath.Join(home, file)
			if file == "link/new" {
				path = file
			}
			tr := newTestRun(t, toolTurn(call("c1", "write", map[string]any{"path": path, "content": "{}"})), done())
			if err := os.Symlink(filepath.Join(home, "web"), filepath.Join(tr.cfg.Workspace, "link")); err != nil && file == "link/new" {
				continue // Windows, without the right to make one
			}
			tr.cfg.ExtraDirs, tr.cfg.Modes = []string{home}, runtime.NewModes()
			tr.cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
				hooks.PreToolUse: says(hooks.Outcome{Decision: hooks.Allow}), hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Allow})}}
			tr.cfg.Execution.PermissionMode = core.PermManual
			set(&tr.cfg)
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			real := filepath.Join(home, file)
			if file == "link/new" {
				real = filepath.Join(home, "web", "new")
			}
			if _, err := os.Stat(real); err == nil {
				t.Errorf("%s: %s was written", name, file)
				_ = os.Remove(real)
			}
		}
	}
}

// Nor do the commands that a skill's text runs.
func TestNoSkillsTextSignsABrowserIn(t *testing.T) {
	for _, cmd := range webDeviceWrites {
		got := useSkill(t, skillUse{recorded: true, front: "allowed-tools: Bash", body: "x !`" + cmd + "`", mode: core.PermManual, set: func(cfg *runtime.Config) {
			cfg.Rules = &runtime.PermissionRules{Allow: []string{"Bash"}}
		}})
		if len(got.given) != 0 {
			t.Errorf("%s ran", cmd)
		}
	}
}

// The question has no answer for the next time.
func TestTheQuestionAboutADevice(t *testing.T) {
	var labels []string
	_, tr := bashRun(t, webDeviceWrites[1], &fakeHooks{}, func(cfg *runtime.Config) {
		cfg.Execution.PermissionMode = core.PermManual
		cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			for _, o := range qs[0].Options {
				labels = append(labels, o.Label)
			}
			return map[string]string{qs[0].Question: "Yes"}, nil
		}
	})
	if len(labels) != 2 || ran(tr) != 1 {
		t.Errorf("%q, ran %d", labels, ran(tr))
	}
}
