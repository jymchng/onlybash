package runtime

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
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

// A "!" path rule carves files out of the rules before it, as documented for
// Claude Code, and never more than that.
func TestCarvedOutPaths(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, c := range []struct {
		name  string
		rules []string
		file  string
		want  ruleDecision
	}{
		{"left out", []string{"Read(*.env)", "Read(!sample.env)"}, "sample.env", ruleNone},
		{"at any depth", []string{"Read(*.env)", "Read(!sample.env)"}, "a/b/sample.env", ruleNone},
		{"with ./", []string{"Read(./*.env)", "Read(!./sample.env)"}, "sample.env", ruleNone},
		{"another file", []string{"Read(*.env)", "Read(!sample.env)"}, "prod.env", ruleDeny},
		{"two of them", []string{"Read(*.env)", "Read(!a.env)", "Read(!b.env)"}, "b.env", ruleNone},
		{"listed first", []string{"Read(!sample.env)", "Read(*.env)"}, "sample.env", ruleDeny},
		{"a later rule", []string{"Read(*.env)", "Read(!sample.env)", "Read(sample.*)"}, "sample.env", ruleDeny},
		{"another tool", []string{"Read(*.env)", "Edit(!sample.env)"}, "sample.env", ruleDeny},
		{"a rule from the project's root", []string{"Read(/*.env)", "Read(!sample.env)"}, "sample.env", ruleDeny},
		{"a rule for home", []string{"Read(~/notes/*)", "Read(!~/notes/a)"}, filepath.Join(home, "notes", "a"), ruleDeny},
		{"a whole folder", []string{"Read(secrets/**)", "Read(!secrets/public/**)"}, "secrets/public/a", ruleDeny},
		{"a folder by name", []string{"Read(secrets)", "Read(!secrets/a)"}, "secrets/a", ruleDeny},
		{"a folder by pattern", []string{"Read(*.d)", "Read(!conf.d/a.d)"}, "conf.d/a.d", ruleDeny},
		{"only its folder", []string{"Read(*.env)", "Read(!public)"}, "public/a.env", ruleDeny},
		{"what is in a folder", []string{"Read(*.env)", "Read(!public/**)"}, "public/a.env", ruleNone},
		{"every file", []string{"Read(*)", "Read(!a)"}, "a", ruleDeny},
		{"nothing before it", []string{"Read(!a)"}, "a", ruleNone},
	} {
		file := c.file
		if !filepath.IsAbs(file) {
			file = filepath.Join(root, filepath.FromSlash(file))
		}
		for _, list := range []ruleDecision{ruleDeny, ruleAsk} {
			r, want := &PermissionRules{Deny: config.CarveOut(c.rules)}, c.want
			if list == ruleAsk {
				if r = (&PermissionRules{Ask: r.Deny}); want == ruleDeny {
					want = ruleAsk
				}
			}
			for tool, detail := range map[string]string{"read": file, "bash": "cat '" + filepath.ToSlash(file) + "'"} {
				if c.name == "every file" && tool == "bash" {
					continue // Read(*) is about the tool only
				}
				if got, rule := r.decide(tool, detail, root); got != want || strings.Contains(rule, "\x00") {
					t.Errorf("%s, %s: %v by %q, want %v", c.name, tool, got, rule, want)
				}
			}
		}
	}
	if got, _ := (&PermissionRules{Allow: []string{"Edit(!a)"}}).decide("edit", "a", root); got != ruleNone {
		t.Errorf("an allow rule with ! allows: %v", got)
	}
}

// A link that is carved out does not open the file it leads to.
func TestCarvedOutLink(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "prod.env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("prod.env", filepath.Join(root, "sample.env")); err != nil {
		t.Skip(err)
	}
	r := &PermissionRules{Deny: config.CarveOut([]string{"Read(*.env)", "Read(!sample.env)"})}
	for tool, detail := range map[string]string{"read": filepath.Join(root, "sample.env"), "bash": "cat sample.env"} {
		if got, _ := r.decide(tool, detail, root); got != ruleDeny {
			t.Errorf("%s: %v", tool, got)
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
