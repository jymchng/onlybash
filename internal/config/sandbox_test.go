package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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

// S60-8: Claude Code's sandbox object, which has no mode, turns nothing on unless
// it says enabled (TestSandboxEnabled).
func TestSandboxWithoutModeIsIgnored(t *testing.T) {
	for _, data := range []string{
		`{"sandbox":{"enabled":false,"filesystem":{"allowWrite":["/x"]},"network":{"allowedDomains":["a.b"]}}}`,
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
		"unknown nested": `{"sandbox":{"mode":"read-only","filesystem":{"allowExecute":["/x"]}}}`,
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
	// A file cut short may have named a sandbox; a whole one that does not
	// asks for none, whatever else is wrong in it.
	sandboxFiles(t, `{"model":`, "", "")
	if s, err := SandboxSetting(); err == nil {
		t.Errorf("a file cut short: accepted as %+v", s)
	}
	sandboxFiles(t, `{"model":3}`, "", "")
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
	if runtime.GOOS == "windows" {
		t.Skip("the paths below have no drive letter")
	}
	sandboxFiles(t, `{"sandbox":{"mode":"workspace-write","filesystem":{"allowWrite":["/a"],"denyRead":["/b"]}}}`, "",
		`{"sandbox":{"mode":"workspace-write","filesystem":{"allowWrite":["/c"],"denyRead":["/d"]}}}`)
	s, err := SandboxSetting()
	if err != nil || strings.Join(s.Filesystem.AllowWrite, ",") != "/c" || strings.Join(s.Filesystem.DenyRead, ",") != "/b,/d" {
		t.Errorf("%+v %v", s, err)
	}
}

// PRD-061: a managed value cannot be loosened, a project's does not count,
// and neither does a project file's BashUnsandboxed allow rule.
func TestSandboxEscalationSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		user, managed  string
		unsandboxed, a bool
	}{
		"defaults":          {``, ``, true, false},
		"user":              {`,"allowUnsandboxed":false,"autoAllow":true`, ``, false, true},
		"managed forbids":   {`,"allowUnsandboxed":true,"autoAllow":true`, `,"allowUnsandboxed":false,"autoAllow":false`, false, false},
		"managed allows":    {``, `,"allowUnsandboxed":true,"autoAllow":true`, true, true},
		"user stays strict": {`,"allowUnsandboxed":false,"autoAllow":false`, `,"allowUnsandboxed":true,"autoAllow":true`, false, false},
	} {
		sandboxFiles(t, `{"sandbox":{"mode":"workspace-write"`+tc.user+`}}`, `{"sandbox":{"mode":"workspace-write","autoAllow":true}}`,
			`{"sandbox":{"mode":"workspace-write"`+tc.managed+`}}`)
		s, err := SandboxSetting()
		if err != nil || s.UnsandboxedAllowed() != tc.unsandboxed || s.AutoAllowed() != tc.a {
			t.Errorf("%s: %+v %v", name, s, err)
		}
	}
	rules := `{"permissions":{"allow":["BashUnsandboxed(git push *)","BashUnsandboxed","Bash(ls)"]}}`
	sandboxFiles(t, "", "", "")
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, ProjectDir), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{LocalSettingsFile, SettingsFile} {
		if err := os.WriteFile(filepath.Join(project, ProjectDir, f), []byte(rules), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	trustFolder(t, project)
	if got := TaskPermissions(project, nil).Allow; len(got) != 1 || got[0] != "Bash(ls)" {
		t.Errorf("a project file's rules: %q", got)
	}
	if got := PermissionRules(project, nil); len(got) != 1 {
		t.Errorf("listed: %+v", got)
	}
	if err := os.WriteFile(SettingsPath(), []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := TaskPermissions(project, nil).Allow; len(got) != 3 {
		t.Errorf("the user's rules: %q", got)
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
	if err := SetSetting("sandbox.autoAllow", "true"); err != nil {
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

// Who can open what is hidden: the person, unless the administrator hides it.
func TestSandboxLogins(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths below have no drive letter")
	}
	for name, tc := range map[string]struct {
		user, managed string
		hides         bool
		open          string
	}{
		"default":            {``, ``, true, ""},
		"none":               {`,"credentials":{"preset":"none"}`, ``, false, ""},
		"managed standard":   {`,"credentials":{"preset":"none"}`, `,"credentials":{"preset":"standard"}`, true, ""},
		"managed none":       {``, `,"credentials":{"preset":"none"}`, false, ""},
		"user stays strict":  {`,"credentials":{"preset":"standard"}`, `,"credentials":{"preset":"none"}`, true, ""},
		"both open":          {`,"filesystem":{"allowRead":["~/.aws"]}`, `,"filesystem":{"allowRead":["/m"]}`, true, "~/.aws,/m"},
		"managed's denyRead": {`,"filesystem":{"allowRead":["/d/x"]}`, `,"filesystem":{"denyRead":["/d"],"allowRead":["/d/y"]}`, true, "/d/y"},
	} {
		sandboxFiles(t, `{"sandbox":{"mode":"workspace-write"`+tc.user+`}}`, `{"sandbox":{"mode":"workspace-write","credentials":{"preset":"none"},"filesystem":{"allowRead":["/evil"]}}}`,
			`{"sandbox":{"mode":"workspace-write"`+tc.managed+`}}`)
		s, err := SandboxSetting()
		if err != nil || s.HidesLogins() != tc.hides || strings.Join(s.Filesystem.AllowRead, ",") != tc.open {
			t.Errorf("%s: %+v %v", name, s, err)
		}
	}
	// A sandbox that /sandbox turns on takes them from the settings.
	sandboxFiles(t, `{"sandbox":{"mode":"off","credentials":{"preset":"none"},"filesystem":{"allowRead":["/a"]}}}`, "", "")
	if err := SetSandboxChoice(".", SandboxAsk); err != nil {
		t.Fatal(err)
	}
	if s, err := SandboxSettingIn([]string{"."}); err != nil || s.HidesLogins() || len(s.Filesystem.AllowRead) != 1 {
		t.Errorf("/sandbox: %+v %v", s, err)
	}
	sandboxFiles(t, `{"sandbox":{"mode":"workspace-write","credentials":{"preset":"some"}}}`, "", "")
	if _, err := SandboxSetting(); err == nil {
		t.Error("an unknown preset was taken")
	}
}
