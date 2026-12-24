package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A managed file that restricts the sandbox without turning it on also binds
// one that --settings or /sandbox turns on.
func TestManagedRestrictsAnotherSandbox(t *testing.T) {
	secret := filepath.ToSlash(filepath.Join(t.TempDir(), "secret"))
	sandboxFiles(t, "", "", `{"sandbox":{"mode":"off","autoAllow":false,"allowUnsandboxed":false,"filesystem":{"denyRead":["`+secret+`"]}}}`)
	yes := true
	check := func(what string, s *SandboxSettings, err error) {
		t.Helper()
		if err != nil || !s.On() || s.AutoAllowed() || s.UnsandboxedAllowed() || !slices.Contains(s.Filesystem.DenyRead, secret) {
			t.Errorf("%s: %+v %v", what, s, err)
		}
	}
	s, err := SandboxSetting(&Settings{Sandbox: &SandboxSettings{Mode: sandboxWorkspaceWrite, AutoAllow: &yes, AllowUnsandboxed: &yes}})
	check("--settings", s, err)
	if err := SetSandboxChoice(".", SandboxAuto); err != nil {
		t.Fatal(err)
	}
	s, err = SandboxSettingIn([]string{"."})
	check("/sandbox", s, err)
}

func TestSandboxChoice(t *testing.T) {
	mode := func(dirs ...string) string {
		t.Helper()
		s, err := SandboxSettingIn(dirs)
		if err != nil {
			t.Fatal(err)
		}
		if s.On() && !s.AutoAllowed() {
			return s.ModeName() + " asks"
		}
		return s.ModeName()
	}
	set := func(dir string, c Choice) {
		t.Helper()
		if err := SetSandboxChoice(dir, c); err != nil {
			t.Fatal(err)
		}
	}
	user, _, _ := sandboxFiles(t, "", "", "")
	repo, other := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// It is the repository's, wherever in it the choice is made, and no other's.
	set(sub, SandboxAsk)
	if mode(repo) != "workspace-write asks" || mode(sub) != "workspace-write asks" || mode(other) != "off" || mode() != "off" {
		t.Errorf("repository %s, folder %s, other %s", mode(repo), mode(sub), mode(other))
	}
	// Of several folders the strictest counts, in any order.
	set(other, SandboxAuto)
	if mode(other) != "workspace-write" || mode(other, repo) != "workspace-write asks" || mode(repo, other) != "workspace-write asks" {
		t.Errorf("%s, %s, %s", mode(other), mode(other, repo), mode(repo, other))
	}
	// Forgetting that a folder is trusted does not lift its sandbox.
	if err := ForgetFolder(repo); err != nil {
		t.Fatal(err)
	}
	if mode(repo) != "workspace-write asks" {
		t.Error("the sandbox went with the trust")
	}
	// A settings file that is stricter stays in force, whatever is chosen.
	if err := os.WriteFile(user, []byte(`{"sandbox":{"mode":"read-only","autoAllow":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Choice{SandboxAuto, SandboxAsk, ""} {
		set(other, c)
		if mode(other) != "read-only asks" {
			t.Errorf("%q: %s", c, mode(other))
		}
	}
	if by := SandboxedBy(other, []string{other, repo}); !slices.Equal(by, []string{user, "/sandbox in " + repo}) {
		t.Errorf("%q", by)
	}
	if err := os.Remove(user); err != nil {
		t.Fatal(err)
	}
	set(repo, "")
	if mode(repo, other) != "off" {
		t.Error("still on")
	}
	// A file that cannot be read stops the run.
	if err := os.WriteFile(filepath.Join(Home(), FolderTrustFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SandboxSettingIn([]string{repo}); err == nil || !strings.Contains(err.Error(), "cannot tell whether") {
		t.Errorf("%v", err)
	}
}
