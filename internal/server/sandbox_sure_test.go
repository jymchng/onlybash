//go:build linux && (amd64 || arm64)

package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// A sandbox that works here and fails once, as when the computer is too busy,
// is not one that is missing: with "enabled" the command waits for it or is
// refused, and never runs without it.
func TestSandboxThatFailsOnce(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	once := filepath.Join(t.TempDir(), "once")
	helper := []string{"/bin/sh", "-c", `if [ ! -e '` + once + `' ]; then : > '` + once + `'; exit 1; fi; exec '` + self + `' ` + sandbox.HelperArg + ` "$@"`, "sh"}
	settings := `{"sandbox":{"enabled":true,"filesystem":{"denyWrite":["` + outside + `"]}}}`
	task, _, results := sandboxRun(t, settings, helper, nil, bash("echo x > '"+outside+"/new'; echo inside > made"))
	if files, _ := os.ReadDir(outside); len(files) != 0 {
		t.Errorf("the command ran without the sandbox: %s %v", task.State, results)
	}
	if task.State != core.TaskCompleted && !strings.Contains(task.Error, "sandbox") {
		t.Errorf("%s: %s", task.State, task.Error)
	}
}
