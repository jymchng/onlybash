package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/termtext"
)

// Every way of opening a conversation in a terminal, with one that is in the
// background and one that is not.
func TestOpenedInATerminalWithItsFlags(t *testing.T) {
	for _, c := range []struct {
		name       string
		args       []string
		background bool
		key        string
		kept       bool
	}{
		{"attach", []string{"attach", "ses_1"}, true, "disallowed_tools", true},
		{"attach", []string{"attach", "ses_1"}, true, "tools", true},
		{"attach", []string{"attach", "ses_1"}, true, "settings", true},
		{"attach", []string{"attach", "ses_1"}, true, "setting_sources", true},
		{"attach", []string{"attach", "ses_1"}, true, "bare", true},
		{"attach an ordinary one", []string{"attach", "ses_1"}, false, "disallowed_tools", true},
		{"resume", []string{"--resume", "ses_1"}, true, "disallowed_tools", true},
		{"continue", []string{"-c"}, true, "tools", true},
		{"resume a stopped one", []string{"--resume", "ses_1"}, true, "disallowed_tools", true},
		{"continue a stopped one", []string{"-c"}, true, "settings", true},
		{"copy", []string{"--resume", "ses_1", "--fork-session"}, true, "disallowed_tools", true},
		{"copy the newest", []string{"-c", "--fork-session"}, true, "disallowed_tools", true},
		{"resume an ordinary one", []string{"--resume", "ses_1"}, false, "disallowed_tools", false},
		{"continue an ordinary one", []string{"-c"}, false, "bare", false},
	} {
		t.Run(c.name+" "+c.key, func(t *testing.T) {
			k := newKeptServer(t, map[string]string{c.key: restricting[c.key]}, c.background, "bypassPermissions")
			person, tty := pseudoTerminal(t)
			_ = unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 120})
			stdin := os.Stdin
			os.Stdin = tty
			defer func() { os.Stdin = stdin }()
			t.Setenv("TERM", "xterm-256color")
			screen := watch(t, person)
			out, done := termtext.Terminal(tty), make(chan int, 1)
			go func() { done <- runCLI(append([]string{"--server", k.URL}, c.args...), out, out) }()
			defer func() {
				for range 40 {
					_, _ = person.WriteString("\x03")
					select {
					case <-done:
						return
					case <-time.After(250 * time.Millisecond):
					}
				}
				t.Error("it does not end")
			}()
			if !screen.wait("❯") {
				t.Fatalf("no prompt: %q", screen.text())
			}
			time.Sleep(300 * time.Millisecond)
			_, _ = person.WriteString("go on")
			time.Sleep(200 * time.Millisecond)
			_, _ = person.WriteString("\r")
			var got sentTurn
			for sent, start := false, time.Now(); !sent; time.Sleep(20 * time.Millisecond) {
				if got, sent = k.last(); !sent && time.Since(start) > 10*time.Second {
					t.Fatalf("nothing was sent: %q", screen.text())
				}
			}
			want := ""
			if c.kept {
				want = restricting[c.key]
			}
			if got.Metadata[c.key] != want {
				t.Errorf("%s is %q, want %q", c.key, got.Metadata[c.key], want)
			}
			// Only the conversation itself goes on in bypassPermissions.
			live := c.background && !strings.HasPrefix(c.name, "copy") && !strings.Contains(c.name, "stopped") || c.args[0] == "attach"
			if got.Execution.Mode == "bypassPermissions" != live {
				t.Errorf("it goes on in %s", got.Execution.Mode)
			}
			if said := strings.Contains(screen.text(), "keeps the flags"); said != c.kept {
				t.Errorf("said so: %v", said)
			}
		})
	}
}
