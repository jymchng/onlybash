package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// sandboxFiles writes the user, project and managed settings ("" for none)
// and returns their paths.
func sandboxFiles(t *testing.T, user, project, managed string) (u, p, m string) {
	t.Helper()
	home, dir, etc := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "")
	t.Chdir(dir)
	u, p, m = filepath.Join(home, SettingsFile), filepath.Join(dir, ProjectDir, SettingsFile), filepath.Join(etc, ManagedFile)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", m)
	for path, data := range map[string]string{u: user, p: project, m: managed} {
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
	return u, p, m
}

// S60-8: Claude Code's sandbox object, which has no mode, turns nothing on.
func TestSandboxWithoutModeIsIgnored(t *testing.T) {
	for _, data := range []string{
		`{"sandbox":{"enabled":true,"filesystem":{"allowWrite":["/x"]},"network":{"allowedDomains":["a.b"]}}}`,
		`{"sandbox":{"Mode":"workspace-write"}}`,
		`{"sandbox":true}`,
	} {
		u, _, _ := sandboxFiles(t, data, "", "")
		if s, err := SandboxSetting(); s != nil || err != nil {
			t.Errorf("%s: %+v %v", data, s, err)
		}
		st, err := LoadSettings()
		if err != nil || st.Sandbox != nil {
			t.Errorf("%s: loaded %+v %v", data, st, err)
		}
		if got := IgnoredKeys()[u]; !reflect.DeepEqual(got, []string{"sandbox"}) {
			t.Errorf("%s: ignored %v", data, got)
		}
	}
}

func TestSandboxInvalidStopsRuns(t *testing.T) {
	for name, data := range map[string]string{
		"unknown mode":   `{"sandbox":{"mode":"strict"}}`,
		"null mode":      `{"sandbox":{"mode":null}}`,
		"unknown key":    `{"sandbox":{"mode":"read-only","enabled":true}}`,
		"unknown nested": `{"sandbox":{"mode":"read-only","filesystem":{"allowRead":["/x"]}}}`,
		"backend":        `{"sandbox":{"mode":"read-only","backend":"bwrap"}}`,
		"protectGit":     `{"sandbox":{"mode":"read-only","protectGit":"none"}}`,
		"relative path":  `{"sandbox":{"mode":"read-only","filesystem":{"denyRead":[".env"]}}}`,
		"pattern":        `{"sandbox":{"mode":"read-only","filesystem":{"denyRead":["~/.ssh/*"]}}}`,
		"whole disk":     `{"sandbox":{"mode":"workspace-write","filesystem":{"allowWrite":["/"]}}}`,
		"broken file":    `{"sandbox":{"mode":"read-only"},`,
	} {
		sandboxFiles(t, data, "", "")
		if s, err := SandboxSetting(); err == nil {
			t.Errorf("%s: accepted as %+v", name, s)
		}
	}
	// A broken file that names no sandbox keeps today's behaviour.
	sandboxFiles(t, `{"model":`, "", "")
	if s, err := SandboxSetting(); s != nil || err != nil {
		t.Errorf("%+v %v", s, err)
	}
}

// S60-8: a project cannot enable, disable or loosen the sandbox.
func TestSandboxProjectScope(t *testing.T) {
	_, p, _ := sandboxFiles(t, "", `{"sandbox":{"mode":"read-only"},"sandboxNetwork":true}`, "")
	if s, err := SandboxSetting(); s != nil || err != nil {
		t.Errorf("a project turned the sandbox on: %+v %v", s, err)
	}
	st, err := LoadSettings()
	if err != nil || st.Sandbox != nil || st.SandboxNetworkOn() {
		t.Errorf("a project opened the network (Docker's too): %v %v", st.SandboxNetworkOn(), err)
	}
	if got := ProjectSandboxFiles(); !reflect.DeepEqual(got, []string{p}) {
		t.Errorf("project files %v", got)
	}

	sandboxFiles(t, `{"sandbox":{"mode":"workspace-write"}}`,
		`{"sandbox":{"mode":"off","filesystem":{"allowWrite":["/home"]}},"sandboxNetwork":true,
		  "env":{"ONLYBASH_SANDBOX_NETWORK":"1","ONLYBASH_MANAGED_SETTINGS":"/x","TMPDIR":"/home","APP_KEEP":"1"}}`, "")
	st, err = LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.Sandbox.ModeName() != "workspace-write" || len(st.Sandbox.Filesystem.AllowWrite) != 0 || st.SandboxNetworkOn() {
		t.Errorf("a project changed the sandbox: %+v network %t", st.Sandbox, st.SandboxNetworkOn())
	}
	if len(st.Env) != 1 || st.Env["APP_KEEP"] != "1" {
		t.Errorf("env %v", st.Env)
	}
}

// S60-8: managed settings win, and the user can only tighten them.
func TestSandboxManaged(t *testing.T) {
	for name, tc := range map[string]struct{ user, managed, mode, backend, git string }{
		"user off":           {`{"mode":"off"}`, `{"mode":"workspace-write"}`, "workspace-write", "", ""},
		"user tighter":       {`{"mode":"read-only"}`, `{"mode":"workspace-write"}`, "read-only", "", ""},
		"managed tighter":    {`{"mode":"workspace-write"}`, `{"mode":"read-only"}`, "read-only", "", ""},
		"user backend":       {`{"mode":"workspace-write","backend":"landlock"}`, `{"mode":"workspace-write"}`, "workspace-write", "", ""},
		"managed git":        {`{"mode":"workspace-write","protectGit":"hooks"}`, `{"mode":"workspace-write","protectGit":"all"}`, "workspace-write", "", "all"},
		"user git":           {`{"mode":"workspace-write","protectGit":"all"}`, `{"mode":"workspace-write","protectGit":"hooks"}`, "workspace-write", "", "all"},
		"managed off is ok":  {`{"mode":"read-only","backend":"landlock"}`, `{"mode":"off"}`, "read-only", "landlock", ""},
		"managed's landlock": {`{"mode":"read-only"}`, `{"mode":"read-only","backend":"landlock"}`, "read-only", "landlock", ""},
	} {
		sandboxFiles(t, `{"sandbox":`+tc.user+`}`, "", `{"sandbox":`+tc.managed+`}`)
		s, err := SandboxSetting()
		if err != nil || s.ModeName() != tc.mode || s.Backend != tc.backend || s.ProtectGit != tc.git {
			t.Errorf("%s: %+v %v", name, s, err)
		}
	}
	sandboxFiles(t, `{"sandbox":{"mode":"workspace-write","filesystem":{"allowWrite":["/a"],"denyRead":["/b"]}}}`, "",
		`{"sandbox":{"mode":"workspace-write","filesystem":{"allowWrite":["/c"],"denyRead":["/d"]}}}`)
	s, err := SandboxSetting()
	if err != nil || strings.Join(s.Filesystem.AllowWrite, ",") != "/c" || strings.Join(s.Filesystem.DenyRead, ",") != "/b,/d" {
		t.Errorf("%+v %v", s, err)
	}
}

func TestSandboxConfigSet(t *testing.T) {
	sandboxFiles(t, "", "", "")
	if err := SetSetting("sandbox.mode", "workspace-write"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting("sandbox.filesystem.denyRead", `["~/.ssh"]`); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting("sandbox.mode", "strict"); err == nil {
		t.Error("an unknown mode was written")
	}
	s, err := SandboxSetting()
	if err != nil || !s.On() || len(s.Filesystem.DenyRead) != 1 {
		t.Errorf("%+v %v", s, err)
	}
}
