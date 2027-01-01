package main

import (
	"os"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/shell"
)

// shellWarning says that the commands run in cmd.exe, which happens on Windows
// without Git, and what to do. Who chose it with ONLYBASH_SHELL knows.
func shellWarning() []string {
	if os.Getenv("ONLYBASH_SHELL") != "" || !shell.IsCmd(shell.Path()) {
		return nil
	}
	return []string{i18n.T("Git for Windows was not found, so commands run in cmd.exe. Models write for Bash, and hooks and plugins need it. Install it: winget install Git.Git · then, in a new window: onlybash restart")}
}
