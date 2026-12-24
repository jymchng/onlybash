package runtime

import (
	goruntime "runtime"
	"strings"
	"testing"
)

func TestCommandSensitiveHeuristic(t *testing.T) {
	ws := "/w"
	cases := map[string]bool{
		"echo hi > /etc/passwd": true,
		"echo hi > /w/out.txt":  false,
		"echo hi > out.txt":     false,
		"cat /etc/hosts":        false,
		"cp a.txt /tmp/x":       true,
		"make > build.log":      false,
	}
	for cmd, want := range cases {
		if goruntime.GOOS == "windows" { // there /w is a folder of the shell
			ws, cmd = "C:/w", strings.Replace(cmd, " /w/", " C:/w/", 1)
		}
		got := commandSensitive(&Config{}, cmd, false, ws)
		if got != want {
			t.Errorf("%q: got %v want %v", cmd, got, want)
		}
	}
}
