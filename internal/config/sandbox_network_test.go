package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Card #415: a project that turns the network on does not hide that the
// person turned it off, whether or not a sandbox was chosen.
func TestSandboxNetworkOff(t *testing.T) {
	const on, off = `{"sandboxNetwork":true}`, `{"sandboxNetwork":false}`
	chosen := &Settings{Sandbox: &SandboxSettings{Mode: "workspace-write"}}
	for name, c := range map[string]struct {
		user, project, local, managed, env string
		flag                               *Settings
		want                               bool
	}{
		"nobody":                       {},
		"nobody, sandbox":              {flag: chosen},
		"on":                           {user: on},
		"user":                         {user: off, want: true},
		"user, project on":             {user: off, project: on, want: true},
		"user, local on":               {user: off, local: on, want: true},
		"user, project on and sandbox": {user: off, project: on, flag: chosen, want: true},
		"project":                      {project: off, want: true},
		"managed":                      {user: on, managed: off, want: true},
		"environment":                  {user: on, env: "false", want: true},
		"environment on":               {env: "true"},
		"not readable":                 {user: "{", want: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("USERPROFILE", dir)
			t.Setenv("ONLYBASH_HOME", filepath.Join(dir, "ob"))
			t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(dir, "managed.json"))
			t.Setenv("ONLYBASH_SANDBOX_NETWORK", c.env)
			project := filepath.Join(dir, "project")
			for path, text := range map[string]string{
				SettingsPath(): c.user, ManagedSettingsPath(): c.managed,
				filepath.Join(project, ProjectDir, SettingsFile):      c.project,
				filepath.Join(project, ProjectDir, LocalSettingsFile): c.local,
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if text != "" {
					if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			t.Chdir(project)
			if got := SandboxNetworkOff(c.flag); got != c.want {
				t.Errorf("off = %v", got)
			}
		})
	}
}
