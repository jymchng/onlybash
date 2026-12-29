// Package shell starts command lines: the agent's bash tool, "!" commands
// and the status line. They are written for a POSIX shell. Windows has none
// of its own, so Git for Windows' bash runs them there, and cmd.exe only
// when Git is not installed.
package shell

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Command is line run by the shell at path (Path, or a person's $SHELL).
func Command(ctx context.Context, path, line string) *exec.Cmd {
	if IsCmd(path) {
		return cmdExe(ctx, path, line)
	}
	if isPowerShell(path) {
		return exec.CommandContext(ctx, path, "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", psBefore+line+psAfter)
	}
	return exec.CommandContext(ctx, path, Args(path, line)...)
}

// Without these, Windows' PowerShell 5.1 reads and writes the console's old
// code page, and every failure of a script or a program exits with 1.
const (
	psBefore = "try{[Console]::OutputEncoding=[Console]::InputEncoding=New-Object Text.UTF8Encoding $false}catch{}\n"
	psAfter  = "\nif(!$?){if($LASTEXITCODE){exit $LASTEXITCODE};exit 1}"
)

// PowerShell is the path of PowerShell 7, else of the one that comes with
// Windows; "" when there is none.
func PowerShell() string {
	for _, name := range []string{"pwsh", "powershell.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func isPowerShell(path string) bool {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
	return base == "pwsh" || base == "powershell"
}

// RefusesFolder says why the shell at path must not run anything in dir, or
// "". In a folder of the network cmd.exe goes to C:\Windows, says so, and
// runs the line there.
func RefusesFolder(path, dir string) string {
	if !IsCmd(path) {
		return ""
	}
	if dir == "" { // this program's
		dir, _ = os.Getwd()
	}
	if !strings.HasPrefix(dir, `\\`) && !strings.HasPrefix(dir, "//") {
		return ""
	}
	return "cmd.exe cannot work in a network folder, so nothing was run. Install Git for Windows (winget install Git.Git), or give the folder a drive letter (net use) and start onlybash there"
}

// IsCmd reports whether path is Windows' cmd.exe, which knows no POSIX syntax.
func IsCmd(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return base == "cmd" || base == "cmd.exe"
}

// IsPosix reports whether path is a shell that reads quotes as sh does.
func IsPosix(path string) bool { return !IsCmd(path) && !isPowerShell(path) }
