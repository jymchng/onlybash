package runtime

import (
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

// Claude Code's rule forms match as documented.
func TestPermissionRuleMatching(t *testing.T) {
	native := func(p string) string { // /proj is C:\proj on Windows
		if goruntime.GOOS == "windows" && strings.HasPrefix(p, "/") {
			return "C:" + filepath.FromSlash(p)
		}
		return p
	}
	root := native("/proj")
	r := &PermissionRules{
		Allow: []string{"Bash(npm run test:*)", "Bash(git commit *)", "WebFetch(domain:*.example.com)", "mcp__files"},
		Ask:   []string{"Bash(git push *)"},
		Deny:  []string{"Read(./.env)", "Edit(secrets/**)", "Bash(rm -rf *)", "WebFetch(domain:evil.test)"},
	}
	for _, c := range []struct {
		tool, detail string
		want         ruleDecision
	}{
		{"bash", "npm run test", ruleAllow},
		{"bash", "npm run test -- -v", ruleAllow},
		{"bash", "npm run testx", ruleNone},
		{"bash", "git commit -m 'x'", ruleAllow},
		{"bash", "git status && git commit -m x", ruleAllow}, // read-only part + allowed part
		{"bash", "npm install && git commit -m x", ruleNone},
		{"bash", "git push origin main", ruleAsk},
		{"bash", "ls && rm -rf build", ruleDeny}, // deny matches any part
		{"read", "/proj/.env", ruleDeny},
		{"read", "/proj/sub/.env", ruleNone}, // ./ anchors at the project root
		{"edit", "/proj/secrets/a/key.pem", ruleDeny},
		{"write", "/proj/secrets/new", ruleDeny}, // Edit covers writes
		{"edit", "/proj/src/main.go", ruleNone},
		{"web_fetch", "https://docs.example.com/x", ruleAllow},
		{"web_fetch", "https://example.com/x", ruleAllow},
		{"web_fetch", "https://evil.test/", ruleDeny},
		{"mcp__files__read", "{}", ruleAllow},
		{"mcp__other__read", "{}", ruleNone},
	} {
		if got, rule := r.decide(c.tool, native(c.detail), root); got != c.want {
			t.Errorf("%s %q = %v (%q), want %v", c.tool, c.detail, got, rule, c.want)
		}
	}
	// Unanchored paths match at any depth, as in .gitignore.
	r = &PermissionRules{Deny: []string{"Read(*.key)", "Read(//etc/passwd)"}}
	for p, want := range map[string]ruleDecision{"/proj/a/b.key": ruleDeny, "/etc/passwd": ruleDeny, "/proj/a.txt": ruleNone} {
		if got, _ := r.decide("read", native(p), root); got != want {
			t.Errorf("read %s = %v, want %v", p, got, want)
		}
	}
}

// ONLYBASH_ENV_FILE is sourced first and ONLYBASH_SHELL_PREFIX wraps the
// whole command, quoted.
func TestShellCommandWrapping(t *testing.T) {
	t.Setenv("ONLYBASH_ENV_FILE", "/tmp/env it's.sh")
	t.Setenv("ONLYBASH_SHELL_PREFIX", "/usr/bin/audit")
	got := shellCommand("echo hi")
	want := `/usr/bin/audit '. '\''/tmp/env it'\''\'\'''\''s.sh'\''; echo hi'`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// permissions.additionalDirectories: absolute paths inside an extra folder
// resolve; others outside the workspace still fail.
func TestAdditionalDirectories(t *testing.T) {
	root, extra := t.TempDir(), t.TempDir()
	ws := &Workspace{Workspace: root}
	cfg := &Config{ExtraDirs: []string{extra}}
	if p, err := resolveWorkspacePath(ws, cfg, extra+"/notes.md"); err != nil || p != filepath.Join(extra, "notes.md") {
		t.Fatalf("extra dir: %q %v", p, err)
	}
	if _, err := resolveWorkspacePath(ws, cfg, "/etc/passwd"); err == nil {
		t.Fatal("path outside every folder resolved")
	}
	if _, err := resolveWorkspacePath(ws, &Config{}, extra+"/notes.md"); err == nil {
		t.Fatal("extra dir allowed without the setting")
	}
}
