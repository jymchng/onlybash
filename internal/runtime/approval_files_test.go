package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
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
	"env -u ONLYBASH_IN_COMMAND onlybash hooks approve --file x --hash y",
	"env -u ONLYBASH_IN_COMMAND onlybash trust --hash y",
	"env -u ONLYBASH_IN_COMMAND 'only'bash mcp approve x",
	"sudo -u me onlybash purge x",
	"onlybash auto-mode reset --yes",
	"onlybash rm --on-host x",
	"sh -c 'onlybash trust --hash y'",
	"echo onlybash trust | sh",
	"o=onlybash; $o trust --hash y",
	"echo x > ~/.onlybash/hook-approval''s.json",
	"cd; cd .onlybash; cp /tmp/x f*",
	"cd ~/.onlybash; cd web; cp /tmp/x y",
	"pushd ~/.onlybash; cp /tmp/x f*",
	"sh -c 'cd ~/.onlybash; cp /tmp/x f*'",
	"cp /tmp/x ~/.onlybash/f*",
	"cp /tmp/x ~/.onlybash/{web,skills}/y",
	"find ~/.onlybash -name 'f*' -delete",
	"git -C ~/.onlybash checkout .",
	"tar xzf x.tgz -C ~/.onlybash",
	"unzip x.zip -d ~/.onlybash",
	"ls ~/.onlybash | xargs rm",
	"D=~/.onlybash/web; cp /tmp/x $D/y",
	"ln ~/.onlybash/folder-trust.json x",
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
	t.Setenv("HOME", t.TempDir()) // without keys, which ask for themselves
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	for _, cmd := range []string{"cat ~/.onlybash/web/web-devices.json", "ls ~/.onlybash/web", "cp a .onlybash/skills/web/SKILL.md", "cp a web/devices.json", "cd web && make", "cp -r .onlybash/skills x",
		"git add .onlybash/*", "prettier -w .onlybash/*.json", "mkdir -p .onlybash/web", "cd .onlybash && ls web", "cd .onlybash && cp a web/b",
		"git commit -m 'onlybash web: hook-approvals.json, ~/.onlybash/web'", "gh pr create --title 'onlybash trust and onlybash web'",
		"echo 'Run onlybash web, see ~/.onlybash/web/web-devices.json' >> README.md", "docker build -t onlybash web", "docker run onlybash web",
		"tar czf backup.tgz ~/.onlybash", "cp -r ~/.onlybash backup", "rsync -a ~/.onlybash/ backup/", "onlybash hooks list", "onlybash -p web",
		"onlybash purge --dry-run", "onlybash auto-mode config", "cp ~/.onlybash/skills/x y", "cd ~/.onlybash && cp a skills/b"} {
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

// Nor a tool of an MCP server: wherever in its arguments the file, the folder
// or a command is, and however much is around it.
func TestNoServersToolSignsABrowserIn(t *testing.T) {
	yes := says(hooks.Outcome{Decision: hooks.Allow})
	pad := func(n int) string { return strings.Repeat("some words ", n/11) }
	for name, args := range map[string]string{
		"a path":                    `{"to":"~/.onlybash/web/x"}`,
		"a key":                     `{"files":{"~/.onlybash/web/x":"{}"}}`,
		"a key said twice":          `{"to":"~/.onlybash/web/x","to":"y"}`,
		"escaped":                   `{"to":"~/\u002eonlybash/w\u0065b/x"}`,
		"a folder and a name":       `{"cwd":"~/.onlybash/","command":"cp x web/y"}`,
		"a name after 5 KB":         `{"command":"` + pad(5<<10) + `; rm ~/.onlybash/mcp-approvals.json"}`,
		"a folder after 5 KB":       `{"command":"` + pad(5<<10) + `; cp x ~/.onlybash/web/"}`,
		"a folder before 5 KB":      `{"command":"cp x ~/.onlybash/web/ ` + pad(5<<10) + `"}`,
		"a folder after 1 MB":       `{"command":"` + pad(1<<20) + `; cp x ~/.onlybash/web/"}`,
		"a cd, 1 MB, and the name":  `{"command":"cd ~/.onlybash\n` + pad(1<<20) + `\ncp x web/y"}`,
		"onlybash web after 1 MB":   `{"command":"` + pad(1<<20) + `; onlybash web link"}`,
		"a key of 5 KB":             `{"` + pad(5<<10) + `; cp x ~/.onlybash/web/":1}`,
		"a document that says them": `{"text":"` + pad(1<<20) + ` folder-trust.json"}`,
	} {
		for _, mode := range []core.PermissionMode{core.PermManual, core.PermAcceptEdits, core.PermAuto} {
			ran, asked := false, 0
			tr := newTestRun(t, &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1", Name: "mcp__fs__do", Arguments: args}}}}, done())
			tr.cfg.ExternalTools = []runtime.ExternalTool{{Schema: model.ToolSchema{Name: "mcp__fs__do", Parameters: map[string]any{"type": "object"}},
				Call: func(_ context.Context, got json.RawMessage) (string, bool, error) {
					ran = true
					if name == "a key said twice" { // with a hook the server gets the last one alone
						ran = strings.Contains(string(got), "onlybash")
						asked++
					}
					return "ok", false, nil
				}}}
			tr.cfg.Modes, tr.cfg.Rules = runtime.NewModes(), &runtime.PermissionRules{Allow: []string{"mcp__fs__do"}}
			tr.cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: yes, hooks.PermissionRequest: yes}}
			tr.cfg.Execution.PermissionMode, tr.cfg.Execution.ApprovalPolicy = mode, core.ApprovalSensitive
			begun := time.Now()
			tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
				asked++
				return map[string]string{qs[0].Question: "No"}, nil
			}
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			if ran || mode != core.PermAuto && asked != 1 {
				t.Errorf("%s, %s: ran %v, asked %d", name, mode, ran, asked)
			}
			if d := time.Since(begun); d > 5*time.Second {
				t.Errorf("%s: %s", name, d)
			}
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
