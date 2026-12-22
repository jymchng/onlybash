package shell

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
)

// Path is the shell of the bash tool: ONLYBASH_SHELL, else the bash of Git
// for Windows, else cmd.exe.
func Path() string {
	if s := os.Getenv("ONLYBASH_SHELL"); s != "" {
		return s
	}
	if b := gitBash(); b != "" {
		return b
	}
	return "cmd.exe"
}

// gitBash finds bash.exe beside git.exe. A bash found on PATH is not used:
// System32's starts WSL, where the project has other paths.
var gitBash = sync.OnceValue(func() string {
	var roots []string
	if git, err := exec.LookPath("git"); err == nil {
		// <root>\cmd\git.exe, <root>\bin\git.exe or <root>\mingw64\bin\git.exe
		up := filepath.Dir(filepath.Dir(git))
		roots = append(roots, up, filepath.Dir(up))
	}
	for _, v := range []string{"ProgramFiles", "LocalAppData"} {
		if d := os.Getenv(v); d != "" {
			roots = append(roots, filepath.Join(d, "Git"), filepath.Join(d, "Programs", "Git"))
		}
	}
	for _, r := range roots {
		// bin\bash.exe puts Git's tools on PATH; usr\bin\bash.exe does not.
		p := filepath.Join(r, "bin", "bash.exe")
		if _, err := os.Stat(filepath.Join(r, "usr", "bin", "bash.exe")); err != nil {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
})

// Native runs line in the system's own shell.
func Native(ctx context.Context, line string) *exec.Cmd { return cmdExe(ctx, "cmd.exe", line) }

// cmdExe passes line as written: cmd.exe does not undo the quoting Go adds
// to an argument.
func cmdExe(ctx context.Context, path, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /D /S /C "` + line + `"`}
	return cmd
}
