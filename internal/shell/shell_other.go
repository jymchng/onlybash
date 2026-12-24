//go:build !windows

package shell

import (
	"context"
	"os"
	"os/exec"
)

// Path is the shell of the bash tool: ONLYBASH_SHELL (Claude Code's
// CLAUDE_CODE_SHELL), else /bin/sh.
//
//go:noinline
func Path() string {
	if s := os.Getenv("ONLYBASH_SHELL"); s != "" {
		return s
	}
	return "/bin/sh"
}

// Native runs line in the system's own shell.
func Native(ctx context.Context, line string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", line)
}

func cmdExe(ctx context.Context, path, line string) *exec.Cmd {
	return exec.CommandContext(ctx, path, "/C", line)
}
