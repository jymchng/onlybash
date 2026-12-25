package runtime

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// program puts an executable file at dir/name; no test runs it.
func program(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if goruntime.GOOS == "windows" {
		p += ".exe"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\ntouch made\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func onPath(t *testing.T, dirs ...string) {
	t.Setenv("PATH", strings.Join(dirs, string(filepath.ListSeparator)))
}

// A name counts only where it leads to the system's program (card #266).
func TestReadOnlyNeedsTheRealProgram(t *testing.T) {
	root, sys := t.TempDir(), t.TempDir()
	for _, n := range []string{"ls", "cat", "touch", "echo"} {
		program(t, sys, n)
	}
	onPath(t, sys)
	own := &Config{Workspace: root}
	for _, cmd := range []string{
		"./ls", "bin/cat f", "../ls", "$PWD/ls", "~/ls", filepath.Join(root, "ls"), "cat f | ./ls", "true && ./ls",
		// variables that decide what runs, or that this reader does not know
		"PATH=. ls", "PATH+=:. ls", "LD_PRELOAD=./x.so ls", "DYLD_INSERT_LIBRARIES=./x ls", "LD_LIBRARY_PATH=. ls",
		"BASH_ENV=./x ls", "ENV=./x ls", "IFS=/ ls", "LANG=C PATH=. ls", "FOO=1 ls",
		"GIT_EXTERNAL_DIFF=./x git diff", "GIT_PAGER=./x git log", "GIT_SSH_COMMAND=./x git remote", "PAGER=./x git log",
		"GIT_CONFIG_COUNT=1 git status", "HOME=. git status", "XDG_CONFIG_HOME=. git status", "GOFLAGS=-toolexec=./x go vet ./...",
		"LESSOPEN=./x less f", "RIPGREP_CONFIG_PATH=./x rg y",
		// words that only look like an assignment, or hide the program in one
		"./x=1 ls", "LANG='x ls ' ./evil", `LANG="x ls " ./evil`, `LANG=x\ ls ./evil`, "a[0]=1 ls",
		// an earlier part of the line
		"PATH=.; ls", "export PATH=.; ls", "alias ls=./ls; ls", "hash -p ./ls ls; ls", ". ./f; ls",
		"ls () ( touch made )\nls", "ls() ( touch made )\nls", "ls ( ) ( touch made ) ; ls", "ls () { touch made; }; ls",
		"printf -v PATH .; ls", `printf "-v" PATH .; ls`, `printf \-v PATH .; ls`, "printf {-v,PATH} .; ls", "printf $'\\x2dv' PATH .; ls",
		"echo {PATH}>/dev/null; ls", "cat {PATH}<f; ls",
	} {
		if readOnlyCommand(cmd, root) {
			t.Errorf("%q counts as read-only", cmd)
		}
		if changesOwnFiles(own, cmd) {
			t.Errorf("accept edits runs %q", cmd)
		}
	}
	for _, cmd := range []string{"./touch a", "bin/mkdir a", "PATH=. touch a", "LD_PRELOAD=./x cp a b", "mv () ( ./x )\nmv a b",
		"touch a && ./ls", "touch {PATH}>f; ls", "touch a; rg --pre=./x y", "touch a; ls > ../f"} {
		if changesOwnFiles(own, cmd) {
			t.Errorf("accept edits runs %q", cmd)
		}
	}
	for _, cmd := range []string{
		"ls", "cat f | ls -la", "rg not-installed", "LANG=C ls", "LC_ALL=C.UTF-8 ls | cat", `TZ="UTC" date`, "NO_COLOR=1 ls",
		"GIT_PAGER=cat git log", "PAGER= git diff", "GIT_OPTIONAL_LOCKS=0 git status", "GOOS=windows CGO_ENABLED=0 go vet ./...",
		`printf '%s\n' a`, `printf "[%s]" a`, `printf '{"a":1}'`, "printf -- '---'", "echo '(a)' \"(b)\"", `grep "(a)" f`,
		`find . \( -name a \)`, "echo {a} < f",
	} {
		if !readOnlyCommand(cmd, root) {
			t.Errorf("%q does not count as read-only", cmd)
		}
	}
	if ls := filepath.Join(sys, "ls"); goruntime.GOOS != "windows" {
		if !readOnlyCommand(ls+" -la", root) {
			t.Error("the path the plain name leads to is the same program")
		}
		if other := program(t, t.TempDir(), "ls"); readOnlyCommand(other, root) {
			t.Error("another program called ls is not ls")
		}
		if !changesOwnFiles(own, filepath.Join(sys, "touch")+" a") {
			t.Error("the system's touch by its path")
		}
	}
}

// A folder of the project in the person's PATH: the name counts unless it
// leads there.
func TestReadOnlyWithProjectFoldersInPath(t *testing.T) {
	root, sys := t.TempDir(), t.TempDir()
	bin := filepath.Join(root, "node_modules", ".bin")
	program(t, sys, "ls")
	program(t, sys, "jq")
	program(t, bin, "jq")
	link := filepath.Join(t.TempDir(), "link")
	linked := os.Symlink(root, link) == nil
	check := func(name string, wantLs, wantJq bool, path ...string) {
		t.Helper()
		onPath(t, path...)
		if got := readOnlyCommand("ls", root); got != wantLs {
			t.Errorf("%s: ls = %v", name, got)
		}
		if got := readOnlyCommand("jq . f", root); got != wantJq {
			t.Errorf("%s: jq = %v", name, got)
		}
		if !readOnlyCommand("echo hi && pwd", root) {
			t.Errorf("%s: the shell's own commands need no PATH", name)
		}
	}
	check("project first", true, false, bin, sys)
	check("project last", true, true, sys, bin)
	check("current folder first", false, false, ".", sys)
	check("empty entry first", false, false, "", sys)
	check("current folder last", true, true, sys, ".")
	if linked {
		check("project by a link", true, false, filepath.Join(link, "node_modules", ".bin"), sys)
	}
}

// The same names in allow rules, session answers and the auto check.
func TestAllowedNamesAreTheRealProgram(t *testing.T) {
	root, sys := t.TempDir(), t.TempDir()
	program(t, sys, "ls")
	onPath(t, sys)
	r := &PermissionRules{Allow: []string{"Bash(ls:*)", "Bash(npm test *)"}}
	for cmd, want := range map[string]ruleDecision{
		"ls -la": ruleAllow, "ls | cat": ruleAllow, "npm test a && ls": ruleAllow,
		"./ls": ruleNone, "PATH=. ls": ruleNone, "ls && ./ls": ruleNone, "npm test a && PATH=. cat f": ruleNone,
		"npm test a && ./cat f": ruleNone, "export PATH=. && ls": ruleNone,
		"ls () ( touch made )\nls": ruleNone, "ls \\\n() ( touch made )\nls": ruleNone,
	} {
		if got, _ := r.decide("bash", cmd, root); got != want {
			t.Errorf("rule: %q = %v, want %v", cmd, got, want)
		}
	}
	m := NewModes()
	m.allow("s", "bash:npm test")
	m.allow("s", "bash:make")
	for cmd, want := range map[string]bool{
		"npm test": true, "LANG=C npm test": true, "npm test && ls": true, "make all": true,
		"./npm test": false, "PATH=. npm test": false, "./make all": false, "npm test && ./ls": false,
		"LANG='x make ' ./evil": false, "make () ( ./evil )\nmake": false,
	} {
		if got := commandAllowedBySession(m, "s", cmd, root); got != want {
			t.Errorf("session: %q = %v, want %v", cmd, got, want)
		}
	}
	for seg, want := range map[string]string{
		"./gradlew build": "./gradlew", "/usr/bin/git status -s": "/usr/bin/git status",
		"DB=x npm test": "DB=x npm test", "A='x npm test ' ./evil": "",
	} {
		if got := commandPrefix(seg); got != want {
			t.Errorf("commandPrefix(%q) = %q, want %q", seg, got, want)
		}
	}
	if !commandDangerous("./cat ~/.onlybash/folder-trust.json", root) {
		t.Error("an unknown program on the person's approvals is dangerous")
	}
}

// Every mode that asks before a script asks before a script called ls.
func TestScriptCalledLsAsksInEveryMode(t *testing.T) {
	root, sys := t.TempDir(), t.TempDir()
	program(t, root, "ls")
	program(t, sys, "ls")
	onPath(t, sys)
	e := NewEngine(Options{})
	for _, mode := range []core.PermissionMode{core.PermManual, core.PermPlan, core.PermAcceptEdits, core.PermDontAsk} {
		cfg := &Config{Workspace: root}
		cfg.Execution.PermissionMode = mode
		for cmd, asks := range map[string]bool{"ls": false, "./ls": true, "PATH=. ls": true} {
			if got := e.wouldAsk(cfg, permExec, "bash", cmd, false); got != asks {
				t.Errorf("%s: %q asks = %v, want %v", mode, cmd, got, asks)
			}
		}
	}
}

// Commands that read run side by side unless an ask rule names them.
func TestReadsRunSideBySideWithoutAskRule(t *testing.T) {
	root, sys := t.TempDir(), t.TempDir()
	program(t, sys, "cat")
	onPath(t, sys)
	e := NewEngine(Options{})
	for _, mode := range []core.PermissionMode{core.PermAuto, core.PermManual, core.PermBypass} {
		for rule, asks := range map[string]bool{"": false, "Bash(git *)": false, "Bash(cat *)": true, "Read(x)": true} {
			cfg := &Config{Workspace: root}
			cfg.Execution.PermissionMode = mode
			if rule != "" {
				cfg.Rules = &PermissionRules{Ask: []string{rule}}
			}
			if got := e.wouldAsk(cfg, permExec, "bash", "cat x", false); got != asks {
				t.Errorf("%s, rule %q: asks = %v", mode, rule, got)
			}
		}
	}
}
