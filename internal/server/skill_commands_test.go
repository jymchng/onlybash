package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// The commands in a skill run where the person trusts the folder that the
// skill came with, or it is their own or a plugin's; and nowhere when
// disableSkillShellExecution is on in any file.
func TestSkillCommandsInARun(t *testing.T) {
	const doc = "---\ndescription: d\nallowed-tools: Bash\n---\nx !`touch RAN; echo INJECT-$((40+2))`"
	const on, off = `{"disableSkillShellExecution":false}`, `{"disableSkillShellExecution":true}`
	const placeholder = "x [shell command execution disabled by policy]"
	for name, c := range map[string]struct {
		where                        string // user, project or plugin
		command                      bool   // the older form
		git, trust                   bool
		user, managed, shared, local string
		runs                         bool
		text                         string // "" for a task that fails
	}{
		"trusted":                            {where: "project", git: true, trust: true, runs: true, text: "x INJECT-42"},
		"trusted, a command file":            {where: "project", command: true, git: true, trust: true, runs: true, text: "x INJECT-42"},
		"not trusted":                        {where: "project", git: true},
		"not trusted, a command file":        {where: "project", command: true, git: true},
		"no repository, so nobody was asked": {where: "project"},
		"the person's own, in such a folder": {where: "user", git: true, runs: true, text: "x INJECT-42"},
		"a plugin":                           {where: "plugin", git: true, runs: true, text: "x INJECT-42"},
		"a plugin's command file":            {where: "plugin", command: true, git: true, runs: true, text: "x INJECT-42"},
		"switched off by the administrator":  {where: "user", git: true, trust: true, managed: off, user: on, shared: on, local: on, text: placeholder},
		"the same for a plugin":              {where: "plugin", git: true, managed: off, user: on, text: placeholder},
		"switched off by the person":         {where: "user", git: true, trust: true, user: off, shared: on, local: on, text: placeholder},
		"switched off by the project":        {where: "user", git: true, shared: off, text: placeholder},
	} {
		t.Run(name, func(t *testing.T) {
			var read string
			w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
				read = req.Messages[len(req.Messages)-1].Content
				return say("ok")
			})
			home := os.Getenv("HOME") // the harness's
			t.Setenv("USERPROFILE", home)
			project, plugin := t.TempDir(), t.TempDir()
			root := map[string]string{"user": filepath.Join(home, ".claude"), "project": filepath.Join(project, ".claude"), "plugin": plugin}[c.where]
			file, typed := filepath.Join(root, "skills", "probe", "SKILL.md"), "/probe"
			if c.command {
				file = filepath.Join(root, "commands", "probe.md")
			}
			files := map[string]string{file: doc, config.SettingsPath(): c.user, config.ManagedSettingsPath(): c.managed,
				filepath.Join(project, ".onlybash", "settings.json"): c.shared, filepath.Join(project, ".onlybash", "settings.local.json"): c.local}
			md := map[string]string{ProjectDirKey: project, NoApprovalQueueKey: "true"}
			if c.where == "plugin" {
				files[filepath.Join(plugin, ".claude-plugin", "plugin.json")] = `{"name":"plug","version":"1.0.0"}`
				md["plugin_dirs"], typed = plugin, "/plug:probe"
			}
			for path, data := range files {
				if data == "" {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if c.git {
				if msg, err := exec.Command("git", "init", "-q", project).CombinedOutput(); err != nil {
					t.Fatalf("%v %s", err, msg)
				}
			}
			if c.trust {
				q, err := config.AskAboutFolder(project)
				if err != nil || q == nil || q.Answer(true) != nil {
					t.Fatal(q, err)
				}
			}
			task := waitTask(t, w.srv, w.mustSubmit("", typed, md))
			_, err := os.Stat(filepath.Join(project, "RAN"))
			if ran := err == nil; ran != c.runs {
				t.Errorf("ran: %v", ran)
			}
			if c.text == "" {
				if task.State != core.TaskFailed || !strings.Contains(task.Error, "not said you trust") || read != "" {
					t.Errorf("%s %q, the model read %q", task.State, task.Error, read)
				}
			} else if task.State != core.TaskCompleted || !strings.HasSuffix(strings.TrimSpace(read), c.text) {
				t.Errorf("%s %q, the model read %q", task.State, task.Error, read)
			}
		})
	}
}
