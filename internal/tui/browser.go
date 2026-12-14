package tui

import (
	"os/exec"
	goruntime "runtime"
)

// openInBrowser opens u in the platform's default browser, best effort.
func openInBrowser(u string) error {
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Start()
}
