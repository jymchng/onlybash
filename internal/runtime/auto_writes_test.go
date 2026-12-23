package runtime

import (
	"context"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// judged is what the permission check does with a command in a mode: "runs",
// "asks" or "refused". No command runs.
func judged(t *testing.T, mode core.PermissionMode, cmd string, set func(*Config)) string {
	t.Helper()
	cfg, _, asked := writing(t, mode, "No")
	for _, f := range []string{"a.txt", ".gitignore", "web/x.go", ".git/config", "lefthook.yml"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(cfg.Workspace, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfg.Workspace, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if goruntime.GOOS != "windows" {
		if err := os.Symlink(t.TempDir(), filepath.Join(cfg.Workspace, "out")); err != nil {
			t.Fatal(err)
		}
	}
	if set != nil {
		set(cfg)
	}
	_, r := NewEngine(Options{}).permitCommand(context.Background(), cfg, cmd, true, &Workspace{Workspace: cfg.Workspace})
	switch {
	case len(*asked) > 0:
		return "asks"
	case r != nil:
		return "refused"
	}
	return "runs"
}

// The files auto mode did not see, and those neither mode lets the agent
// write (card #232).
func TestWritesNeitherModeAllows(t *testing.T) {
	for _, cmd := range []string{
		"echo x > ~/.bashrc", "echo x > ~/x", "echo x >~/x", `echo x > "$HOME/x"`, "echo x > ${HOME}/x", "echo x 2>/outside/file", "echo x 1>/outside/file", "echo x >> ~/x", "echo x >>/outside/f",
		"echo x >| ~/x", "echo x >|/outside/f", "echo x &> ~/x", "echo x &>/outside/f", "echo x >& ~/x", "echo x <> ~/x", "echo x | tee ~/x", "echo x | tee a.txt ~/x", "echo x | tee -a ~/x",
		"echo x > $LOG", `echo x > "$LOG"`, "echo x > $(cat a.txt)", "echo x | tee $LOG", "echo x > ../x", "echo x > web/../../x",
		"cd .. && echo x > y", "cd ~ && echo x > y", "cd web; cd ../..; echo x > y", "cd $D && echo x > y", "cd web && echo x > ../../y",
		"(echo x > ~/x)", "for i in a; do echo x > ~/x; done", "cat a.txt; echo `echo x > ~/x`", "cat > ~/x <<'EOF'\nx\nEOF",
		// Protected, also in the project and by a program.
		"echo x > .git/config", "echo x >> .git/hooks/pre-commit", "echo x > .envrc", "echo x > web/.vscode/tasks.json", "echo x > .onlybash/settings.json", "cd web && echo x > ../.git/config",
		"cp a.txt .git/config", "mv a.txt .git/hooks/pre-commit", "cp a.txt .git/hooks/", "touch .git/x", "rm .git/config", "rm -rf .git", "mkdir -p .git/hooks", "sed -i s/a/b/ .git/config", "cp a.txt \"$HOME/.bashrc\"", "cp a.txt $D/.bashrc",
		"rm *.yml", "rm .git/*", "sort -o .git/config a.txt", "git diff --output=.git/config", "uniq a.txt .git/config",
		// Outside, by a program.
		"cp a.txt ~/x", "mv a.txt ../x", "touch ~/x", "mkdir -p /outside/x", "rm ~/x", "sed -i s/a/b/ ~/x",
	} {
		for mode, want := range map[core.PermissionMode]string{core.PermAuto: "refused", core.PermAcceptEdits: "asks"} {
			if got := judged(t, mode, cmd, nil); got != want {
				t.Errorf("%s: %s: %s", mode, cmd, got)
			}
		}
	}
	if goruntime.GOOS == "windows" {
		return
	}
	for _, cmd := range []string{"echo x > out/x", "cp a.txt out/", "cp a.txt out", "rm out/x"} {
		if a, b := judged(t, core.PermAuto, cmd, nil), judged(t, core.PermAcceptEdits, cmd, nil); a != "refused" || b != "asks" {
			t.Errorf("through a link: %s: auto %s, acceptEdits %s", cmd, a, b)
		}
	}
}

// Ordinary work in the project needs no answer in either mode.
func TestWritesBothModesAllow(t *testing.T) {
	for _, cmd := range []string{
		"echo x > a.txt", "echo x >> web/new.txt", "echo '<a> b > c' > a.html", "echo x > a 2>&1", "echo x > /dev/null 2>&1", "echo x 2>/dev/null", "ls >&2", "> empty", "echo x &> log",
		"printf 'a\\n' > a.txt", "echo x > .gitignore", "cat a.txt web/x.go > all.txt", "grep -rn x . | sort > found.txt", "git diff > x.patch", "ls *.go > files",
		"cat > a.go <<'EOF'\npackage a // it's `x` $(y) > /etc/x\nEOF", "cat > a.txt <<EOF\nplain\nEOF", "cat <<'EOF' >> a.txt && ls\nx\nEOF",
		"mkdir -p a/b && touch a/b/c", "cp a.txt b.txt", "cp -r web copy", "mv a.txt web/", "rm a.txt", "rm -f web/*.go", "rmdir empty", "cp *.txt web/", "LANG=C cp a.txt b", "timeout 5 mv a.txt b",
		"sed -i 's/a/b/g' web/x.go", "sed -i.bak -e 's|a|b|' a.txt", "sed -n '1,5p' a.txt > b", "cd web && echo x > y", "cd web && rm x.go", "echo $HOME > a.txt", "date > stamp",
	} {
		for _, mode := range []core.PermissionMode{core.PermAuto, core.PermAcceptEdits} {
			if got := judged(t, mode, cmd, nil); got != "runs" {
				t.Errorf("%s: %s: %s", mode, cmd, got)
			}
		}
	}
	// Auto mode does not stop what it cannot know in an argument.
	for _, cmd := range []string{`rm "$f"`, "mkdir -p src/{a,b}", "cp a.txt $D", "make > build.log", "cd a && cd b && touch x", "ln -s a.txt b"} {
		if got := judged(t, core.PermAuto, cmd, nil); got != "runs" {
			t.Errorf("auto: %s: %s", cmd, got)
		}
	}
}

// What accept-edits mode still asks about.
func TestAcceptEditsStillAsks(t *testing.T) {
	for _, cmd := range []string{
		"make > build.log", "go test > a.txt", "echo x | tee a.txt", "chmod +x a.txt", "ln -s ~/x b", "python3 -c x > a",
		"rm $f", "cp a.txt $D", "touch -d x a.txt", "touch *.txt", "LANG=C touch a.txt", "cp ~/x a.txt", "cp -t web a.txt", "cp --target-directory=/x a.txt", "cp -s ~/x a.txt",
		"sed -i 's/a/b/e' a.txt", "sed -i 's/a/b/w x' a.txt", "sed -n 'w x' a.txt > b", "sed -i 1e a.txt", "sed -i -f s a.txt", "sed -i../x s/a/b/ a.txt", "sed --in-place s/a/b/ a.txt",
		"echo a.txt | xargs rm", "LD_PRELOAD=./x cp a.txt b", "PATH=. ; ls > a", "./ls > a", "$X > a", "echo $(make) > a", "echo `make` > a", "echo x > a; make", "echo x > a & make",
		"if ls; then echo x > a; fi", "exec > a", "ls() { make; }; ls > a", "echo \"${x:-'}\" > a; make #'\"", "echo $'a\\'b' > a", "cat <(make) > a",
		"awk '{print > \"x\"}' a.txt > b", "find . -delete > a", "cd web && git diff > a", "cd out2/.. && cd web && echo x > a",
		"cat > a <<EOF\nx\\\nEOF\necho '\nEOF\nmake #'", "( ( cat > a <<EOF\n'\nEOF\nmake '\n) )", "cat > a <<EOF\n$(make)\nEOF",
	} {
		if got := judged(t, core.PermAcceptEdits, cmd, nil); got != "asks" {
			t.Errorf("%s: %s", cmd, got)
		}
	}
	for cmd := range map[string]bool{"echo x > a": true, "rm a.txt": true, "sort -o b a.txt": true, "cd web && rm x.go": true} {
		if got := judged(t, core.PermManual, cmd, nil); got != "asks" {
			t.Errorf("manual: %s: %s", cmd, got)
		}
		if got := judged(t, core.PermBypass, cmd, nil); got != "runs" {
			t.Errorf("bypass: %s: %s", cmd, got)
		}
	}
}

// In accept-edits mode the question about a file command says which file, and
// its lasting answer is for that line, not for every cp.
func TestAcceptEditsQuestionNamesTheFile(t *testing.T) {
	cfg, _, asked := writing(t, core.PermAcceptEdits, "Yes, and don't ask again for")
	for _, cmd := range []string{"cp a.txt .git/config", "cp a.txt .git/config", "cp a.txt .git/hooks/x", "cp a.txt b.txt"} {
		if !permitTool(cfg, permExec, "bash", cmd) {
			t.Errorf("%s: refused", cmd)
		}
	}
	if len(*asked) != 2 || !strings.Contains((*asked)[0].Question, "\n\nIt would write to .git/config (a protected file).\n\n") ||
		(*asked)[0].Options[1].Label != "Yes, and don't ask again for exactly this command this session" {
		t.Errorf("asked %+v", *asked)
	}
	// An answer for cp given in manual mode does not cover them either.
	cfg, _, asked = writing(t, core.PermManual, "Yes, and don't ask again for")
	permitTool(cfg, permExec, "bash", "cp a.txt b.txt")
	cfg.Execution.PermissionMode = core.PermAcceptEdits
	permitTool(cfg, permExec, "bash", "cp a.txt .git/config")
	if len(*asked) != 2 {
		t.Errorf("asked %d times", len(*asked))
	}
}

// Rules, additional folders and the sandbox count in auto mode too.
func TestAutoModeWritesWithApproval(t *testing.T) {
	extra := t.TempDir()
	file := filepath.ToSlash(filepath.Join(extra, "x"))
	for name, c := range map[string]struct {
		cmd  string
		set  func(*Config)
		want string
	}{
		"edit rule":            {"echo x > ~/logs/x", func(c *Config) { c.Rules.Allow = []string{"Edit(~/logs/**)"} }, "runs"},
		"edit rule, protected": {"echo x > ~/.bashrc", func(c *Config) { c.Rules.Allow = []string{"Edit(~/**)"} }, "refused"},
		"exact line":           {"echo x > ~/x", func(c *Config) { c.Rules.Allow = []string{"Bash(echo x > ~/x)"} }, "runs"},
		"additional folder":    {"echo x > '" + file + "'", func(c *Config) { c.ExtraDirs = []string{extra} }, "runs"},
		"without it":           {"echo x > '" + file + "'", nil, "refused"},
		"sandbox":              {"echo x > ~/x", func(c *Config) { c.Sandbox = &SandboxInfo{AutoAllow: true} }, "runs"},
		"own worktree":         {"echo x > .onlybash/worktrees/a/f", nil, "runs"},
		"its .git":             {"echo x > .onlybash/worktrees/a/.git/config", nil, "refused"},
	} {
		if got := judged(t, core.PermAuto, c.cmd, c.set); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	cfg, _, _ := writing(t, core.PermAuto, "No")
	_, r := NewEngine(Options{}).permitCommand(context.Background(), cfg, "echo x > ~/x", true, &Workspace{Workspace: cfg.Workspace})
	if r == nil || !strings.Contains(r.Data["error"].(string), "It would write to ~/x (outside the project).") {
		t.Errorf("%+v", r)
	}
}
