package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Commands know the home folder (card #300), so lines that did nothing there
// now write to it. No mode that looks at files lets one through unasked, with
// a real, temporary home folder. Only the check runs, no command.
func TestWritesToHomeAreSeen(t *testing.T) {
	for _, cmd := range []string{
		"echo x > ~/.bashrc", "echo x >> ~/notes", `echo x > "$HOME/notes"`, "echo x > ${HOME}/notes", "echo x > $HOME/notes", "echo x | tee ~/notes",
		"touch ~/notes", "mkdir -p ~/d", "cp main.go ~/", "cp main.go ~", `cp main.go "$HOME"`, "cp main.go $HOME", "cp main.go ${HOME}", "mv main.go ~/d/", "sed -i s/a/b/ ~/notes",
		"cd && touch notes", "cd; touch notes", "cd ~ && touch notes", "cd ~/d && touch notes", "cd $HOME && touch notes", `cd "$HOME" && touch notes`, `cd "${HOME}/d" && cp main.go x`, "cd -- && touch notes",
		"cd && echo x > notes", "cd $HOME && echo x > notes",
		"git config --global alias.x '!sh'", "git config --global core.pager x", "git -C web config --global core.pager x", "npm config set prefix /x", "npm config set registry http://x", "go env -w GOFLAGS=-x", "pip config set global.index-url http://x",
	} {
		for mode, want := range map[core.PermissionMode]string{core.PermManual: "asks", core.PermAcceptEdits: "asks", core.PermAuto: "refused"} {
			if got := judged(t, mode, cmd, nil); got != want {
				t.Errorf("%s: %s: %s", mode, cmd, got)
			}
		}
	}
	// The project may be in the home folder, and is no less free for it;
	// looking at settings changes none.
	for _, cmd := range []string{"touch notes", "touch ~/work/app/notes", `touch "$HOME/work/app/notes"`, `cd "$HOME/work/app" && touch notes`,
		"git config --global --list", "git config --global user.name", "git config get --global user.name", "git config user.name x", "npm config get registry", "go env GOCACHE", "echo '$HOME' > notes"} {
		if got := judged(t, core.PermAuto, cmd, func(cfg *Config) {
			home, _ := os.UserHomeDir()
			cfg.Workspace = filepath.Join(home, "work", "app")
			if err := os.MkdirAll(cfg.Workspace, 0o755); err != nil {
				t.Fatal(err)
			}
		}); got != "runs" {
			t.Errorf("in the project: %s: %s", cmd, got)
		}
	}
}

// Path rules mean the same folder as ~ in the command.
func TestHomeRulesSeeHome(t *testing.T) {
	for cmd, want := range map[string]bool{
		"cat ~/open/x": true, `cat "$HOME/open/x"`: true, "cat '$HOME/secret/x'": true, "cat ~/secret/x": false, "cat $HOME/secret/x": false, `cat "$HOME/secret/x"`: false,
		"cd ~/secret && cat x": false, "cd && cat secret/x": false, "cd $HOME && cat secret/x": false, "cat < ~/secret/x": false,
	} {
		cfg, _, _ := writing(t, core.PermAuto, "No")
		cfg.Rules.Deny = []string{"Read(~/secret/**)"}
		if got := permitTool(cfg, permExec, "bash", cmd); got != want {
			t.Errorf("%s: runs = %t", cmd, got)
		}
	}
}

// Every spelling of the home folder that a shell now follows is a dangerous
// removal, in bypass mode too. The check reads text; nothing is run.
func TestCriticalRemovalOfRealHome(t *testing.T) {
	for _, target := range []string{"~", "~/", "~/*", "$HOME", `"$HOME"`, "${HOME}", "$HOME/", `"$HOME"/*`, "~/work/..", "/home/ann"} {
		for _, prefix := range []string{"", "cd /tmp && ", "true; "} {
			why, asked := criticalRun(t, prefix+"rm -rf "+target, "", func(c *Config) { c.Execution.PermissionMode = core.PermBypass })
			if len(asked) != 1 || why == "" || !strings.Contains(asked[0].Question, "critical path") {
				t.Errorf("%srm -rf %s: asked %d, %q", prefix, target, len(asked), why)
			}
		}
	}
	for _, line := range []string{"cd && rm -rf *", "cd; rm -rf .", "cd ~ && rm -rf *", "cd $HOME && rm -rf *", `cd "$HOME" && rm -rf ./*`} {
		if _, asked := criticalRun(t, line, "", func(c *Config) { c.Execution.PermissionMode = core.PermBypass }); len(asked) != 1 {
			t.Errorf("%s: asked %d", line, len(asked))
		}
	}
}
