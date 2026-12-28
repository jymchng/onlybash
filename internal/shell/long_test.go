package shell

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// Linux takes 128 KiB for an argument: a long file written with a heredoc is
// more than that.
func TestLongLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows takes 32,767 characters for the whole command line, in parts or not")
	}
	text := strings.Repeat("a \"line\" with $1, `x`, ünï and \\ in it\n", 9000) // 370 KB
	line := "cat > \"$HOME/out\" <<'EOF'\n" + text + "EOF\nset -- $# \"$0\"; echo \"$@\"; cat \"$HOME/out\"; exit 3"
	ran := 0
	for _, name := range []string{"sh", "bash", "dash", "zsh", "ksh"} {
		path, err := exec.LookPath(name)
		if err != nil || IsCmd(Path()) {
			continue
		}
		ran++
		cmd := Command(context.Background(), path, line)
		cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
		out, err := cmd.Output()
		if want := "0 " + path + "\n" + text; cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 3 || string(out) != want {
			t.Errorf("%s: %v, %d bytes, want %d: %.80q", name, err, len(out), len(want), out)
		}
	}
	if ran == 0 {
		t.Skip("no shell of this kind")
	}
	for _, path := range []string{"/bin/sh", "/usr/bin/fish"} {
		if got := Args(path, "echo a"); len(got) != 2 || got[1] != "echo a" {
			t.Errorf("%s: %q", path, got)
		}
	}
}
