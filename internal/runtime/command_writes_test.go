package runtime

import (
	"context"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
)

// writing is a run with allow rules in a project with a folder "web"; no
// command runs, only the permission check does. HOME is another folder.
func writing(t *testing.T, mode core.PermissionMode, answer string, allow ...string) (*Config, *fakeStore, *[]core.Question) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, store, asked := asking(t, answer)
	cfg.Execution.PermissionMode = mode
	cfg.Rules.Allow = allow
	return cfg, store, asked
}

// A rule for a command does not allow writing to just any file (card #194).
func TestAllowedCommandDoesNotWriteAnywhere(t *testing.T) {
	rules := []string{"Bash(go test:*)", "Bash(tee *)", "Bash(cd *)", "Bash(cd web && go test:*)"}
	for _, cmd := range []string{
		"go test > ~/.bashrc", "go test >> ~/.bashrc", "go test >| ~/.bashrc", "go test &> ~/.bashrc", "go test &>> ~/.bashrc", "go test >& ~/.bashrc",
		"go test 2>~/.bashrc", "go test <> ~/.bashrc", "go test >~/.bashrc 2>&1", "go test 2>&1 >/etc/x", "> ~/.bashrc go test", "go test {fd}>~/.bashrc",
		"echo x | tee ~/.bashrc", "echo x | tee -a ok.txt ~/.bashrc", "echo x | tee -- ~/.bashrc",
		"go test > ../x", "go test > web/../../x", "cd .. && go test > x", "cd web && go test > ../../x", "cd web && go test > ../x", // the cd may fail

		"go test > .git/config", "go test > .git/hooks/pre-commit", "go test > web/.GIT/config", "go test > .onlybash/settings.local.json", "go test > .envrc", "go test > .vscode/tasks.json", "go test > '.husky/x'",
		`go test > "$LOG"`, "go test > $LOG", "go test > *.log", "go test > {a,b}", "go test > ~ann/x", "go test > link", "go test > out/x",
		"cd web; cd ..; go test > x", "cd - && go test > x", "cd $D && go test > x", "cd && go test > x",
		"go test $(go test > ~/.bashrc)", "go test `go test > ~/.bashrc`", "for i in a; do go test > ~/.bashrc; done", "while go test > ~/.bashrc; do go test; done", "(go test > ~/.bashrc)",
	} {
		for _, mode := range []core.PermissionMode{core.PermManual, core.PermAcceptEdits} {
			cfg, _, asked := writing(t, mode, "No", rules...)
			outside := t.TempDir()
			if goruntime.GOOS != "windows" {
				for name, to := range map[string]string{"link": filepath.Join(outside, "f"), "out": outside} {
					if err := os.Symlink(to, filepath.Join(cfg.Workspace, name)); err != nil {
						t.Fatal(err)
					}
				}
			} else if strings.HasSuffix(cmd, "> link") || strings.HasSuffix(cmd, "> out/x") {
				continue
			}
			if permitTool(cfg, permExec, "bash", cmd) || len(*asked) != 1 {
				t.Errorf("%s: %s: ran, or asked %d times", mode, cmd, len(*asked))
			}
		}
	}
}

// What writes no file, or a file the mode lets the agent change, needs no
// question.
func TestAllowedCommandWritesUnasked(t *testing.T) {
	never := []string{"go test", "go test > /dev/null", "go test >/dev/null 2>&1", "go test 2>&1", "go test 2>/dev/null", "go test &>/dev/null", "go test >&2", "go test 2>&-",
		"go test -run 'a > b'", `go test -run "a > ~/.bashrc"`, `go test -run a\>b`, "go test < in.txt", "echo x | tee /dev/null", "echo x | tee /dev/stderr", "cd web && go test 2>/dev/null"}
	inside := []string{"go test > build.log", "go test > build.log 2>&1", "go test >> web/x.txt", "go test 2>'my log'", "go test > ./web/../x", "go test > new/x", "echo x | tee build.log", "cd web && go test > x", "go test > .gitignore"}
	for mode, free := range map[core.PermissionMode]bool{core.PermManual: false, core.PermAcceptEdits: true} {
		for i, cmd := range append(never[:len(never):len(never)], inside...) {
			cfg, _, asked := writing(t, mode, "No", "Bash(go test:*)", "Bash(tee *)", "Bash(cd web && go test:*)")
			if want := free || i < len(never); permitTool(cfg, permExec, "bash", cmd) != want {
				t.Errorf("%s: %s: runs unasked is not %v: %+v", mode, cmd, want, *asked)
			}
		}
	}
	// An absolute path in the project, and one in an additional folder.
	cfg, _, _ := writing(t, core.PermAcceptEdits, "No", "Bash(go test:*)")
	extra := t.TempDir()
	cfg.ExtraDirs = []string{extra}
	for _, dir := range []string{cfg.Workspace, extra} {
		if !permitTool(cfg, permExec, "bash", "go test > '"+filepath.Join(dir, "x.log")+"'") {
			t.Errorf("%s asks", dir)
		}
		if permitTool(cfg, permExec, "bash", "go test > '"+filepath.Join(dir, ".git", "config")+"'") {
			t.Errorf("%s: .git is written unasked", dir)
		}
	}
}

// Rules about the file count, and a rule for exactly the line.
func TestRulesForTheTarget(t *testing.T) {
	const line = "go test > ~/x.log"
	for name, c := range map[string]struct {
		cmd   string
		mode  core.PermissionMode
		allow []string
		set   func(*PermissionRules)
		runs  bool
		asks  int
	}{
		"exact":              {line, core.PermManual, []string{"Bash(go test:*)", "Bash(" + line + ")"}, nil, true, 0},
		"exact, other file":  {"go test > ~/y.log", core.PermManual, []string{"Bash(go test:*)", "Bash(" + line + ")"}, nil, false, 1},
		"every command":      {line, core.PermManual, []string{"Bash"}, nil, true, 0},
		"every command *":    {line, core.PermManual, []string{"Bash(*)"}, nil, true, 0},
		"edit rule":          {line, core.PermManual, []string{"Bash(go test:*)", "Edit(~/x.log)"}, nil, true, 0},
		"write rule":         {line, core.PermManual, []string{"Bash(go test:*)", "Write(~/*.log)"}, nil, true, 0},
		"edit rule, project": {"go test > a.log", core.PermManual, []string{"Bash(go test:*)", "Edit(*.log)"}, nil, true, 0},
		"edit, protected":    {"go test > ~/.bashrc", core.PermManual, []string{"Bash(go test:*)", "Edit(~/**)"}, nil, false, 1},
		"all edits, project": {"go test > a.log", core.PermManual, []string{"Bash(go test:*)", "Edit"}, nil, true, 0},
		"all edits, outside": {line, core.PermManual, []string{"Bash(go test:*)", "Edit"}, nil, false, 1},
		"only the edit rule": {line, core.PermManual, []string{"Edit(~/x.log)"}, nil, false, 1},
		"ask rule":           {"go test > a.log", core.PermAcceptEdits, []string{"Bash(go test:*)"}, func(r *PermissionRules) { r.Ask = []string{"Edit(*.log)"} }, false, 1},
		"deny rule":          {"go test > a.log", core.PermAcceptEdits, []string{"Bash(go test:*)"}, func(r *PermissionRules) { r.Deny = []string{"Edit(*.log)"} }, false, 0},
		"bypass":             {line, core.PermBypass, []string{"Bash(go test:*)"}, nil, true, 0},
		"dontAsk":            {line, core.PermDontAsk, []string{"Bash(go test:*)"}, nil, false, 0},
		"dontAsk, no file":   {"go test 2>&1", core.PermDontAsk, []string{"Bash(go test:*)"}, nil, true, 0},
	} {
		cfg, _, asked := writing(t, c.mode, "No", c.allow...)
		if c.set != nil {
			c.set(cfg.Rules)
		}
		if permitTool(cfg, permExec, "bash", c.cmd) != c.runs || len(*asked) != c.asks {
			t.Errorf("%s: runs is not %v, or asked %d times", name, c.runs, len(*asked))
		}
	}
	// A hook that allows has seen the whole line.
	cfg, _, _ := writing(t, core.PermManual, "No", "Bash(go test:*)")
	ctx := context.WithValue(context.Background(), hookedCallKey{}, hookedCall{decision: hooks.Allow})
	if NewEngine(Options{}).permit(ctx, cfg, permExec, "bash", line, false) != nil {
		t.Error("a hook's allow asks")
	}
}

// A home folder may be behind a link that is itself below a link (/var on
// macOS), or have a short name on Windows: the rules hold for each spelling.
func TestHomeRulesBehindLinks(t *testing.T) {
	top := t.TempDir()
	link := func(to, at string) {
		t.Helper()
		if err := os.Symlink(to, at); err != nil {
			t.Skip(err) // Windows without the right to make links
		}
	}
	for _, d := range []string{"r/001/.ssh", "r/002", "keys", "elsewhere"} {
		if err := os.MkdirAll(filepath.Join(top, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(top, "r"), filepath.Join(top, "var"))
	link(filepath.Join(top, "var", "001"), filepath.Join(top, "var", "002", "ann"))
	home := filepath.Join(top, "var", "002", "ann")
	link(filepath.Join(top, "elsewhere"), filepath.Join(home, "out"))
	link(filepath.Join(top, "keys"), filepath.Join(home, ".keys"))
	homes := []string{home, filepath.Join(top, "var", "001"), filepath.Join(top, "r", "001"), filepath.Join(top, "r", "002", "ann")}

	decide := func(r *PermissionRules, p, root string) ruleDecision {
		d, _ := r.decide("write", p, root)
		return d
	}
	if err := os.Mkdir(filepath.Join(home, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	link("logs", filepath.Join(home, "in"))
	for _, h := range homes {
		for file, runs := range map[string]bool{"logs/x": true, "other": false, ".bashrc": false, "out/x": false} {
			cfg, _, _ := writing(t, core.PermManual, "No", "Bash(go test:*)", "Edit(~/logs/**)", "Edit(~/out/**)", "Edit(~/.bashrc)")
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			cmd := "go test > '" + filepath.Join(h, filepath.FromSlash(file)) + "'"
			if permitTool(cfg, permExec, "bash", cmd) != runs {
				t.Errorf("%s: runs is not %v", cmd, runs)
			}
			// The project may be spelled in as many ways.
			cfg.Workspace, cfg.Rules.Allow, cfg.Execution.PermissionMode = home, []string{"Bash(go test:*)"}, core.PermAcceptEdits
			if want := file == "logs/x" || file == "other"; permitTool(cfg, permExec, "bash", cmd) != want {
				t.Errorf("in the project: %s: runs is not %v", cmd, want)
			}
		}
		abs := "//" + strings.TrimPrefix(filepath.ToSlash(h), "/")
		for _, rule := range []string{"Edit(~/.ssh/**)", "Edit(~/.ssh/id)", "Edit(~/.ssh)", "Edit(~/.s*/id)", "Edit(" + abs + "/.ssh/**)", "Edit(" + abs + "/.ssh/id)"} {
			for _, other := range homes {
				for _, root := range append(homes, filepath.Join(top, "project")) {
					if decide(&PermissionRules{Deny: []string{rule}}, filepath.Join(other, ".ssh", "id"), root) != ruleDeny {
						t.Errorf("in %s: %s does not deny %s", root, rule, other)
					}
				}
			}
		}
		for _, other := range homes { // h is the project
			for _, rule := range []string{"Edit(./in/**)", "Edit(/in/x)", "Edit(logs/**)", "Edit(~/in/**)"} {
				if decide(&PermissionRules{Deny: []string{rule}}, filepath.Join(other, "logs", "x"), h) != ruleDeny {
					t.Errorf("in %s: %s does not deny %s", h, rule, other)
				}
			}
			if decide(&PermissionRules{Allow: []string{"Edit(~/logs/**)"}}, filepath.Join(other, "logs", "x"), h) != ruleAllow {
				t.Errorf("in %s: ~/logs is not allowed as %s", h, other)
			}
			if decide(&PermissionRules{Deny: []string{"Edit(~/.ssh/**)"}}, filepath.Join(other, "x"), h) == ruleDeny {
				t.Errorf("another file of %s is denied", other)
			}
		}
	}
	// A deny rule follows a link in its own path; an allow rule does not, as
	// the agent may have made it.
	key := filepath.Join(top, "keys", "id")
	if decide(&PermissionRules{Deny: []string{"Edit(~/.keys/**)"}}, key, home) != ruleDeny || decide(&PermissionRules{Allow: []string{"Edit(~/.keys/**)"}}, key, home) == ruleAllow {
		t.Error("a link in the rule's path")
	}
}

// In auto mode the rule no longer approves the write; auto mode's own check
// decides, as without the rule.
func TestAutoModeJudgesTheWrite(t *testing.T) {
	outside := filepath.ToSlash(filepath.Join(t.TempDir(), "x"))
	for cmd, runs := range map[string]bool{"go test > build.log": true, "go test > " + outside: false, "go test 2>&1": true} {
		cfg, _, asked := writing(t, core.PermAuto, "No", "Bash(go test:*)")
		_, r := NewEngine(Options{}).permitCommand(context.Background(), cfg, cmd, true, &Workspace{Workspace: cfg.Workspace})
		if (r == nil) != runs || len(*asked) != 0 {
			t.Errorf("%s: %+v, asked %d", cmd, r, len(*asked))
		}
	}
}

// With sandbox.autoAllow the sandbox limits the files; nothing changes.
func TestSandboxLimitsTheWrite(t *testing.T) {
	cfg, _, asked := writing(t, core.PermManual, "No", "Bash(go test:*)")
	cfg.Sandbox = &SandboxInfo{AutoAllow: true}
	if _, r := NewEngine(Options{}).permitCommand(context.Background(), cfg, "go test > ~/x", true, &Workspace{Workspace: cfg.Workspace}); r != nil || len(*asked) != 0 {
		t.Errorf("%+v, asked %d", r, len(*asked))
	}
}

// The prompt says what is not allowed, and its lasting answers cover that
// line only.
func TestPromptForAWrite(t *testing.T) {
	cfg, store, asked := writing(t, core.PermManual, "No", "Bash(go test:*)")
	ask := func(cmd string) core.Question {
		*asked = nil
		permitTool(cfg, permExec, "bash", cmd)
		if len(*asked) != 1 {
			t.Fatalf("%s: asked %d", cmd, len(*asked))
		}
		return (*asked)[0]
	}
	for cmd, want := range map[string]string{
		"go test > ../x":       "The command is allowed, but not writing to ../x (outside the project).",
		"go test > .git/x":     "The command is allowed, but not writing to .git/x (a protected file).",
		"go test > a 2>b":      "The command is allowed, but not writing to a, b (this mode asks before files change).",
		`go test > "$LOG"`:     "The command is allowed, but not writing to a file whose name is not known before it runs.",
		"go test > a; echo>$B": "", // echo with a redirection needs its own approval
		"make > ../x":          "",
	} {
		q := ask(cmd)
		if want == "" && strings.Contains(q.Question, "is allowed") || !strings.Contains(q.Question, want) {
			t.Errorf("%s: %q", cmd, q.Question)
		}
	}
	const exact = "Yes, and don't ask again for exactly this command this session"
	for cmd, c := range map[string]struct{ session, project string }{
		"go test > a.log":      {exact, "Bash(go test > a.log)"},
		"go test > .git/x":     {exact, ""},
		`go test > "$LOG"`:     {"", ""},
		"go test $(x) > a":     {"", ""},
		"make > a.log":         {exact, "Bash(make > a.log)"},
		"git push > /dev/null": {"Yes, and don't ask again for `git push` commands this session", "Bash(git push:*)"},
	} {
		q := ask(cmd)
		session := ""
		if strings.HasSuffix(q.Options[1].Label, "this session") {
			session = q.Options[1].Label
		}
		if session != c.session || offeredRule(q) != c.project {
			t.Errorf("%s: offers %q and %q", cmd, session, offeredRule(q))
		}
	}
	// Where edits are free the rule stays as wide as without the file.
	cfg.Execution.PermissionMode = core.PermAcceptEdits
	if q := ask("make x > a.log"); offeredRule(q) != "Bash(make x > a.log)" || !strings.Contains(q.Options[1].Label, "`make`") {
		t.Errorf("%+v", q.Options)
	}
	if q := ask("go vet -x > a.log && go build > b.log"); strings.Contains(q.Question, "is allowed") {
		t.Errorf("%q", q.Question)
	}

	cfg, store, asked = writing(t, core.PermManual, "Yes, and don't ask again for", "Bash(go test:*)")
	for range 2 {
		if !permitTool(cfg, permExec, "bash", "go test > a.log") {
			t.Error("refused")
		}
	}
	if len(*asked) != 1 || len(store.saved) != 0 {
		t.Errorf("asked %d, saved %v", len(*asked), store.saved)
	}
	permitTool(cfg, permExec, "bash", "go test > b.log")
	if len(*asked) != 2 {
		t.Error("the answer covers another file")
	}
	// The session answer for a command does not cover a file either.
	cfg, _, asked = writing(t, core.PermManual, "Yes, and don't ask again for")
	permitTool(cfg, permExec, "bash", "make x")
	permitTool(cfg, permExec, "bash", "make y 2>/dev/null")
	if len(*asked) != 1 {
		t.Errorf("asked %d", len(*asked))
	}
	permitTool(cfg, permExec, "bash", "make > ~/.bashrc")
	if len(*asked) != 2 || !strings.Contains((*asked)[1].Question, "is allowed, but not writing to ~/.bashrc") {
		t.Errorf("asked %+v", *asked)
	}
}
