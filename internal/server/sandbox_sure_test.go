//go:build linux && (amd64 || arm64)

package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// failsOnce is a sandbox helper that works but for its first start.
func failsOnce(t *testing.T) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	once := filepath.Join(t.TempDir(), "once")
	return []string{"/bin/sh", "-c", `if [ ! -e '` + once + `' ]; then : > '` + once + `'; exit 1; fi; exec '` + self + `' ` + sandbox.HelperArg + ` "$@"`, "sh"}
}

// A sandbox that works here and fails once, as when the computer is too busy,
// is not one that is missing: the command waits for it or is refused, and never
// runs without it.
func TestSandboxThatFailsOnce(t *testing.T) {
	for _, more := range []string{`"enabled":true`, `"enabled":true,"failIfUnavailable":false`, `"enabled":true,"failIfUnavailable":true`, `"mode":"workspace-write"`} {
		outside := t.TempDir()
		settings := `{"sandbox":{` + more + `,"filesystem":{"denyWrite":["` + outside + `"]}}}`
		task, _, results := sandboxRun(t, settings, failsOnce(t), nil, bash("echo x > '"+outside+"/new'; echo inside > made"))
		if files, _ := os.ReadDir(outside); len(files) != 0 {
			t.Errorf("%s: the command ran without the sandbox: %s %v", more, task.State, results)
		}
		if task.State != core.TaskCompleted && !strings.Contains(task.Error, "sandbox") {
			t.Errorf("%s: %s: %s", more, task.State, task.Error)
		}
		t.Logf("%s: %s", more, task.State)
	}
}

// One that breaks in the middle of a turn refuses each command from then on,
// also in the background, and the turn goes on.
func TestSandboxThatBreaksInATurn(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(t.TempDir(), "broken")
	outside := t.TempDir()
	helper := []string{"/bin/sh", "-c", `if [ -e '` + broken + `' ]; then exit 1; fi; exec '` + self + `' ` + sandbox.HelperArg + ` "$@"`, "sh"}
	settings := `{"sandbox":{"enabled":true,"failIfUnavailable":false,"filesystem":{"allowWrite":["` + filepath.Dir(broken) + `"]}}}`
	leave := "touch '" + outside + "/new' made"
	task, project, results := sandboxRun(t, settings, helper, nil, bash("touch '"+broken+"' first"), bash(leave),
		model.ToolCall{Name: "bash", Arguments: toJSON(map[string]any{"command": leave, "run_in_background": true})})
	needSandbox(t, task)
	if _, err := os.Stat(filepath.Join(project, "first")); err != nil || task.State != core.TaskCompleted {
		t.Fatalf("%s %s: %v", task.State, task.Error, results)
	}
	files, _ := os.ReadDir(outside)
	if _, err := os.Stat(filepath.Join(project, "made")); err == nil || len(files) != 0 {
		t.Error("a command ran without the sandbox")
	}
	if len(results) != 3 || !strings.Contains(results[1], "nothing was run") { // the shell in the background says it when it ends
		t.Errorf("%v", results)
	}
}
