package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// In -p /import only lists, and names the command that imports.
func TestImportOnlyListsInPrint(t *testing.T) {
	n := 0
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { n++; return answer("ok"), nil })
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, home)
	}
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	if err := os.MkdirAll(filepath.Join(home, "codex", "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "codex", "prompts", "a.md"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"/import codex", "/import codex --yes"} {
		task := waitTask(t, w.srv, w.mustSubmit("", prompt, map[string]string{ProjectDirKey: t.TempDir(), NoApprovalQueueKey: "true"}))
		if s := task.Result; task.State != core.TaskCompleted || n != 0 || !strings.Contains(s, "command a") || !strings.Contains(s, "onlybash import codex --yes") {
			t.Errorf("%s: %s, %d requests\n%s", prompt, task.State, n, s)
		}
		if _, err := os.Stat(filepath.Join(config.Home(), "commands")); err == nil {
			t.Errorf("%s wrote", prompt)
		}
	}
}
