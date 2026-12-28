package runtime

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestRefusesCd(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := func(p string) string {
		p = filepath.Join(home, filepath.FromSlash(p))
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	code, app, src, secret, cwd := dir("code"), dir("code/app"), dir("code/app/src"), dir("secret"), dir("work")
	modules := dir("work/a/node_modules")
	for _, tc := range []struct {
		name, rule string
		target     string
		match      bool
	}{
		{"one segment", "Cd(~/code/*)", app, true},
		{"not two", "Cd(~/code/*)", src, false},
		{"nor the folder itself", "Cd(~/code/*)", code, false},
		{"all below", "Cd(~/code/**)", src, true},
		{"and the folder itself", "Cd(~/code/**)", code, true},
		{"the whole path", "Cd(~/code)", app, false},
		{"that folder", "Cd(~/code)", code, true},
		{"an absolute path", "Cd(/" + filepath.ToSlash(secret) + ")", secret, true},
		{"at any depth", "Cd(**/node_modules)", modules, true},
		{"below the folder it is in", "Cd(**/app)", app, false},
		{"every folder", "Cd", src, true},
		{"every folder, with a star", "Cd(*)", src, true},
		{"another tool", "Read(~/code/**)", app, false},
	} {
		if filepath.VolumeName(home) != "" && tc.name == "an absolute path" {
			continue
		}
		if got := RefusesCd(nil, []string{tc.rule}, tc.target, cwd) != ""; got != tc.match {
			t.Errorf("deny, %s: %s for %s: %v", tc.name, tc.rule, tc.target, got)
		}
		allowed := RefusesCd([]string{tc.rule}, nil, tc.target, cwd) == ""
		if want := tc.match || tc.name == "another tool"; allowed != want {
			t.Errorf("allow, %s: %s for %s: %v", tc.name, tc.rule, tc.target, allowed)
		}
	}
	if RefusesCd([]string{"Cd(~/**)"}, []string{"Cd(~/secret)"}, secret, cwd) == "" {
		t.Error("an allow rule won over a deny rule")
	}

	// Links: a → b → secret.
	a, b := filepath.Join(cwd, "a-link"), filepath.Join(home, "b-link")
	if os.Symlink(secret, b) != nil || os.Symlink(b, a) != nil {
		t.Skip("no links here")
	}
	for _, rule := range []string{"Cd(~/secret)", "Cd(~/b-link)", "Cd(./a-link)"} {
		if RefusesCd(nil, []string{rule}, a, cwd) == "" {
			t.Errorf("%s was passed through a link", rule)
		}
	}
	// A rule that names the link covers the folder behind it.
	if RefusesCd(nil, []string{"Cd(~/b-link)"}, secret, cwd) == "" {
		t.Error("the folder behind the denied link is open")
	}
	// On the list must be the folder it really is.
	if RefusesCd([]string{"Cd(~/work/**)"}, nil, a, cwd) == "" {
		t.Error("a link in an allowed folder led out of it")
	}
	if why := RefusesCd([]string{"Cd(~/secret)"}, nil, a, cwd); why != "" {
		t.Error(why)
	}
}

// What was allowed for the rest of the session was about its folder.
func TestSessionGrantsEndWithTheFolder(t *testing.T) {
	m := NewModes()
	m.In("s", "/a")
	m.allow("s", "bash:npm test")
	byHook := PermissionRules{byHooks: m.hookRules("s")}
	for _, list := range []string{"allow", "deny"} {
		byHook.byHooks.change(list, func([]string) []string { return []string{"Bash(" + list + " *)"} })
	}
	hooked := func(cmd string) ruleDecision { d, _ := byHook.decide("bash", cmd, ""); return d }
	m.In("s", "/a")
	if !m.allowed("s", "bash:npm test") || hooked("allow x") != ruleAllow {
		t.Error("gone in the same folder")
	}
	_ = m.Set("s", core.PermAcceptEdits)
	m.In("s", "/b")
	if m.allowed("s", "bash:npm test") || hooked("allow x") != ruleNone {
		t.Error("still allowed in another folder")
	}
	if hooked("deny x") != ruleDeny {
		t.Error("what a hook denied is free again")
	}
	if mode, _ := m.Get("s"); mode != core.PermAcceptEdits {
		t.Errorf("the mode changed: %s", mode)
	}
}

// A hook's rule for all commands does not cover what is the person's alone.
func TestHooksRulesLeaveApprovalsAlone(t *testing.T) {
	r := PermissionRules{byHooks: &sessionRules{lists: map[string][]string{"allow": {"Bash", "Edit"}}}}
	for _, c := range []struct {
		tool, detail string
		want         ruleDecision
	}{{"bash", "make", ruleAllow}, {"bash", "onlybash hooks approve", ruleNone}, {"edit", "/h/hook-approvals.json", ruleNone}, {"edit", "/h/a.go", ruleAllow}} {
		if d, _ := r.decide(c.tool, c.detail, "/h"); d != c.want {
			t.Errorf("%s: %d", c.detail, d)
		}
	}
}
