package tui

import (
	"bytes"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #436: the terminal checks a hook's sequence by itself, and sends it
// past tmux and GNU screen.
func TestWriteSequence(t *testing.T) {
	for _, c := range []struct{ tmux, screen, seq, want string }{
		{"", "", "\x1b]9;hi\x1b\\\a", "\x1b]9;hi\x1b\\\a"},
		{"/tmp/x", "", "\x1b]9;hi\x1b\\\a", "\x1bPtmux;\x1b\x1b]9;hi\x1b\x1b\\\x1b\\\a"},
		{"", "1.x", "\x1b]9;hi\x1b\\\a", "\x1bP\x1b]9;hi\a\x1b\\\a"},
		{"", "", "\x1b]9;hi\a\x1b]52;c;AA\a", ""},
		{"/tmp/x", "", "\x1b[2J", ""},
	} {
		t.Setenv("TMUX", c.tmux)
		t.Setenv("STY", c.screen)
		var out bytes.Buffer
		if writeSequence(&out, c.seq); out.String() != c.want {
			t.Errorf("%q: %q, want %q", c.seq, out.String(), c.want)
		}
	}
}

// Only a live event rings: not one of a conversation that is opened later.
func TestHookSequenceOnce(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("STY", "")
	for age, want := range map[time.Duration]string{0: "\a", time.Minute: ""} {
		var out bytes.Buffer
		m := newModel(Options{Client: client.New("http://127.0.0.1:1"), Out: &out})
		if cmd := m.hookSequence(&core.Event{Type: "hook.finished", At: time.Now().Add(-age), Data: map[string]any{"terminal_sequence": "\a"}}); cmd != nil {
			cmd()
		}
		if out.String() != want {
			t.Errorf("%s old: %q", age, out.String())
		}
	}
}

// DirectoryAdded is for a new folder of a conversation that has begun.
func TestFolderHook(t *testing.T) {
	had := []string{"/src/web", "/lib"}
	for dir, want := range map[string]bool{"/other": true, "/src": true, "/src/web2": true, "/src/web": false, "/src/web/a": false, "/lib/x": false} {
		m := newModel(Options{Client: client.New("http://127.0.0.1:1")})
		if m.folderHook(dir, had) != nil {
			t.Errorf("%s: before the first prompt", dir)
		}
		if m.sessionID = "ses_1"; (m.folderHook(dir, had) != nil) != want {
			t.Errorf("%s: want %v", dir, want)
		}
	}
}
