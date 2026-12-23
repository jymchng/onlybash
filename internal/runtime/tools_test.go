package runtime

import "testing"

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
		got := commandSensitive(&Config{}, cmd, false, ws)
		if got != want {
			t.Errorf("%q: got %v want %v", cmd, got, want)
		}
	}
}
