package config

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSandboxCredentials(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths have no drive letter")
	}
	names := func(s *SandboxSettings) string {
		return strings.Join(s.HiddenPaths(), ",") + " " + strings.Join(s.HiddenVars(), ",")
	}
	const own = `{"sandbox":{"mode":"workspace-write","filesystem":{"denyRead":["/r"],"allowRead":["/u"]},"credentials":{"files":[{"path":"/u","mode":"deny"}],"envVars":[{"name":"GITHUB_TOKEN","mode":"deny"}]}}}`
	const managed = `{"sandbox":{"mode":"workspace-write","credentials":{"files":[{"path":"/m","mode":"deny"}],"envVars":[{"name":"NPM_TOKEN","mode":"mask"}]}}}`
	sandboxFiles(t, own, `{"sandbox":{"mode":"workspace-write","credentials":{"files":[{"path":"/p","mode":"deny"}]}}}`, "")
	if s, err := SandboxSetting(); err != nil || names(s) != "/r,/u GITHUB_TOKEN" || !s.HidesLogins() || len(s.Filesystem.AllowRead) != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	// The administrator's come on top, and what they hide only they open.
	_, _, m := sandboxFiles(t, own, "", managed)
	if s, err := SandboxSetting(); err != nil || names(s) != "/r,/u,/m GITHUB_TOKEN,NPM_TOKEN" || len(s.Filesystem.AllowRead) != 0 {
		t.Errorf("%+v %v", s, err)
	}
	// --settings adds, to a sandbox that is on and to one that is off.
	flag := parseFlag(t, `{"sandbox":{"mode":"workspace-write","credentials":{"envVars":[{"name":"X","mode":"deny"}]}}}`)
	if s, err := SandboxSetting(flag); err != nil || !strings.HasSuffix(names(s), "GITHUB_TOKEN,NPM_TOKEN,X") || FlagProblem(flag) != nil {
		t.Errorf("%+v %v", s, err)
	}
	if err := os.Remove(m); err != nil {
		t.Fatal(err)
	}
	save(t, SettingsPath(), strings.Replace(own, "workspace-write", "off", 1))
	if s, err := SandboxSetting(flag); err != nil || names(s) != "/r,/u X,GITHUB_TOKEN" {
		t.Errorf("%+v %v", s, err)
	}
	for _, bad := range []string{`"files":[{"path":"x","mode":"deny"}]`, `"files":[{"path":"/x/*","mode":"deny"}]`, `"files":[{"path":"/x"}]`,
		`"envVars":[{"name":"A=B","mode":"deny"}]`, `"envVars":[{"name":"A","mode":"hide"}]`, `"envVars":[{"mode":"deny"}]`} {
		save(t, SettingsPath(), `{"sandbox":{"mode":"workspace-write","credentials":{`+bad+`}}}`)
		if s, err := SandboxSetting(); err == nil || !strings.Contains(err.Error(), "sandbox.credentials.") {
			t.Errorf("%s: %+v %v", bad, s, err)
		}
	}
}

// Claude Code's object: what cannot count is left out and said, the rest counts.
func TestSandboxCredentialsOfClaudeCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths have no drive letter")
	}
	limitsHome(t, `{"sandbox":{"enabled":true,"credentials":{
		"files":[{"path":"~/.pgpass","mode":"deny"},{"path":"~/.kube/**","mode":"deny"},{"path":"~/.config/gh/hosts.yml","mode":"mask","injectHosts":["api.github.com"]},{"path":"./here","mode":"deny"},{"path":"~/x","mode":"what"}],
		"envVars":[{"name":"GITHUB_TOKEN","mode":"mask"},{"name":"NPM_TOKEN","mode":"deny"},{"name":"","mode":"deny"}]}}}`, "", "")
	s, err := SandboxSetting()
	if err != nil || !slices.Equal(s.HiddenPaths(), []string{"~/.pgpass", "~/.kube", "~/.config/gh/hosts.yml"}) || !slices.Equal(s.HiddenVars(), []string{"GITHUB_TOKEN", "NPM_TOKEN"}) {
		t.Fatalf("%+v %v", s, err)
	}
	said := strings.Join(Limits(true, nil), "\n")
	for _, want := range []string{"hosts.yml in ", "GITHUB_TOKEN in ", "is hidden, not masked", "files ./here in ", "files ~/x in "} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not in\n%s", want, said)
		}
	}
	if strings.Contains(said, "pgpass") || strings.Contains(said, "NPM_TOKEN") {
		t.Errorf("said of one that counts:\n%s", said)
	}
}
