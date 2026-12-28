package config

import (
	"os"
	"path/filepath"
	"testing"
)

// envFiles writes the four settings files, each with an env block; "" for
// none. The project is outside git, so its local file needs trust.
func envFiles(t *testing.T, user, shared, local, managed string) (project string) {
	t.Helper()
	project = t.TempDir()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
	t.Chdir(project)
	sharedPath, localPath := projectSettingsPaths(project)
	if err := os.MkdirAll(filepath.Dir(sharedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, env := range map[string]string{SettingsPath(): user, sharedPath: shared, localPath: local, ManagedSettingsPath(): managed} {
		if env == "" {
			continue
		}
		if err := os.WriteFile(path, []byte(`{"env":`+env+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if q, err := AskAboutFolder(project); err != nil {
		t.Fatal(err)
	} else if q != nil {
		if err := q.Answer(true); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

// The env block takes the place of the shell's value, the administrator's
// last; a committed file only fills in what the shell has not.
func TestEnvBlockWinsOverShell(t *testing.T) {
	for name, c := range map[string]struct{ user, shared, local, managed, want string }{
		"nothing":                          {want: "shell"},
		"user":                             {user: "user", want: "user"},
		"local":                            {user: "user", local: "local", want: "local"},
		"managed":                          {user: "user", local: "local", managed: "managed", want: "managed"},
		"managed alone":                    {managed: "managed", want: "managed"},
		"a committed file":                 {shared: "shared", want: "shell"},
		"a committed file over the user's": {user: "user", shared: "shared", want: "user"},
	} {
		t.Run(name, func(t *testing.T) {
			block := func(v string) string {
				if v == "" {
					return ""
				}
				return `{"APP_MODE":"` + v + `"}`
			}
			t.Setenv("APP_MODE", "shell")
			envFiles(t, block(c.user), block(c.shared), block(c.local), block(c.managed))
			t.Cleanup(LeaveFolder)
			if _, err := Load(); err != nil {
				t.Fatal(err)
			}
			if got := os.Getenv("APP_MODE"); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
			LeaveFolder()
			if got := os.Getenv("APP_MODE"); got != "shell" {
				t.Errorf("after leaving: %q", got)
			}
		})
	}
}

// Without a value of the shell a committed file sets one, and leaving the
// folder takes it back.
func TestEnvBlockFillsIn(t *testing.T) {
	t.Setenv("APP_MODE", "")
	os.Unsetenv("APP_MODE")
	envFiles(t, "", `{"APP_MODE":"shared"}`, "", "")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("APP_MODE"); got != "shared" {
		t.Errorf("%q", got)
	}
	LeaveFolder()
	if got, ok := os.LookupEnv("APP_MODE"); ok {
		t.Errorf("after leaving: %q", got)
	}
}

// What says where settings are read stays the shell's, and a model or an
// address in the block counts from the first start on.
func TestEnvBlockAndOwnVariables(t *testing.T) {
	t.Setenv("ANTHROPIC_MODEL", "shell-model")
	t.Setenv("ONLYBASH_PROVIDER", "")
	t.Setenv("ONLYBASH_MODEL", "")
	envFiles(t, `{"ONLYBASH_HOME":"/nowhere","ONLYBASH_MANAGED_SETTINGS":"/nowhere","HOME":"/nowhere","ANTHROPIC_MODEL":"block-model"}`, "", "", "")
	t.Cleanup(LeaveFolder)
	home, managed, user := Home(), ManagedSettingsPath(), os.Getenv("HOME")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if Home() != home || ManagedSettingsPath() != managed || os.Getenv("HOME") != user {
		t.Errorf("moved to %s, %s, %s", Home(), ManagedSettingsPath(), os.Getenv("HOME"))
	}
	if cfg.Model != "block-model" {
		t.Errorf("model %q", cfg.Model)
	}
}

// --settings does not get past the administrator either.
func TestEnvBlockManagedOverFlag(t *testing.T) {
	envFiles(t, "", "", "", `{"APP_MODE":"managed"}`)
	s, err := ParseTaskFlag(`{"env":{"APP_MODE":"flag","APP_OTHER":"flag"}}`, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Env["APP_MODE"]; ok || s.Env["APP_OTHER"] != "flag" {
		t.Errorf("%v", s.Env)
	}
}
