package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Both systems of the CI have PowerShell.
func TestPowerShellCommand(t *testing.T) {
	path := PowerShell()
	if path == "" {
		t.Skip("no PowerShell here")
	}
	script := filepath.Join(t.TempDir(), "x.ps1")
	if err := os.WriteFile(script, []byte("exit 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		line, out string
		code      int
	}{
		{`Write-Output "a b"`, "a b", 0},
		{`$input | ForEach-Object { "got $_" }`, "got ü", 0},
		{`& "` + script + `"`, "", 2},
		{"& '" + script + "'; Write-Output 'after' # said", "after", 0},
		{`exit 3`, "", 3},
		{`throw "x"`, "", 1},
	} {
		cmd := Command(context.Background(), path, c.line)
		cmd.Stdin = strings.NewReader("ü\n")
		out, _ := cmd.Output()
		if got := strings.TrimSpace(string(out)); got != c.out || cmd.ProcessState.ExitCode() != c.code {
			t.Errorf("%s: %q, code %d; want %q, code %d", c.line, got, cmd.ProcessState.ExitCode(), c.out, c.code)
		}
	}
}
