package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// What sandbox.credentials names is in no command, although GITHUB_TOKEN
// stays otherwise.
func TestSandboxCredentialsInRuns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GITHUB_TOKEN", "hush-github")
	t.Setenv("PLAIN_NAME", "hush-plain")
	if err := os.WriteFile(filepath.Join(home, ".pgpass"), []byte("hush-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	for more, seen := range map[string]bool{
		``: true,
		`,"credentials":{"files":[{"path":"~/.pgpass","mode":"deny"}],"envVars":[{"name":"GITHUB_TOKEN","mode":"deny"},{"name":"PLAIN_NAME","mode":"mask"}]}`: false,
	} {
		task, _, results := sandboxRun(t, `{"sandbox":{"mode":"workspace-write"`+more+`}}`, sandbox.HelperCommand(), nil, bash(`echo "$GITHUB_TOKEN $PLAIN_NAME"; cat ~/.pgpass`))
		needSandbox(t, task)
		out := strings.Join(results, "")
		for _, secret := range []string{"hush-github", "hush-plain", "hush-file"} {
			if strings.Contains(out, secret) != seen || task.State != core.TaskCompleted {
				t.Errorf("%q: %s seen %v\n%s %s", more, secret, !seen, out, task.Error)
			}
		}
	}
}
