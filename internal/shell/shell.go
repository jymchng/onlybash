// Package shell starts command lines: the agent's bash tool, "!" commands
// and the status line. They are written for a POSIX shell. Windows has none
// of its own, so Git for Windows' bash runs them there, and cmd.exe only
// when Git is not installed.
package shell

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// Command is line run by the shell at path (Path, or a person's $SHELL).
func Command(ctx context.Context, path, line string) *exec.Cmd {
	if IsCmd(path) {
		return cmdExe(ctx, path, line)
	}
	return exec.CommandContext(ctx, path, "-c", line)
}

// IsCmd reports whether path is Windows' cmd.exe, which knows no POSIX syntax.
func IsCmd(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return base == "cmd" || base == "cmd.exe"
}
