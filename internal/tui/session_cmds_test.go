package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenameCommand(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40

	m.execCommandArgs("/rename", "")
	if got := stripANSI(strings.Join(m.history, "")); !strings.Contains(got, "Couldn't generate a name: no conversation yet. Usage: /rename <name>") {
		t.Fatalf("no-conversation reply missing: %q", got)
	}

	m.execCommandArgs("/rename", "  my\tstudy ")
	if m.opts.SessionTitle != "my study" || m.pendingTitle != "my study" {
		t.Fatalf("title %q pending %q", m.opts.SessionTitle, m.pendingTitle)
	}
	if got := stripANSI(strings.Join(m.history, "")); !strings.Contains(got, "Session renamed to: my study") {
		t.Fatalf("rename reply missing: %q", got)
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "my study") {
		t.Fatalf("title not on the input rule: %s", view)
	}

	// Without a name, one is made from the first prompt.
	m.history = append(m.history, RenderUserTurn(m.opts, "fix the flaky login test in auth package please now"))
	m.execCommandArgs("/rename", "")
	if m.opts.SessionTitle != "fix the flaky login test in" {
		t.Fatalf("generated title %q", m.opts.SessionTitle)
	}
}

func TestExportCommand(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	dir, _ = os.Getwd() // links resolved

	m := newModel(plainOpts())
	m.width, m.height = 400, 40 // the path stays on one line
	m.history = append(m.history, RenderUserTurn(m.opts, "say hello"), RenderAssistant(m.opts, "Hello.", 80)+"\n")

	m.execCommandArgs("/export", "named")
	data, err := os.ReadFile(filepath.Join(dir, "named.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "❯ say hello") || !strings.Contains(text, "Hello.") || strings.Contains(text, "\x1b[") {
		t.Fatalf("export text: %q", text)
	}
	if !strings.Contains(stripANSI(strings.Join(m.history, "")), "Conversation exported to "+filepath.Join(dir, "named.txt")) {
		t.Fatal("export reply missing")
	}

	m.execCommandArgs("/export", "")
	matches, _ := filepath.Glob(filepath.Join(dir, "conversation-*.txt"))
	if len(matches) != 1 {
		t.Fatalf("default export files: %v", matches)
	}
}

func TestBackgroundCommand(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	if cmd := m.execCommand("/background"); cmd != nil {
		t.Fatal("nothing to background, yet a command ran")
	}
	if got := stripANSI(strings.Join(m.history, "")); !strings.Contains(got, "Nothing to background yet. Send a message first.") {
		t.Fatalf("reply missing: %q", got)
	}

	next, cmd := m.Update(backgroundedMsg{sessionID: "ses_1", title: "my study"})
	if cmd == nil {
		t.Fatal("backgrounding should quit the TUI")
	}
	bg := next.(model).backgrounded
	var target *BackgroundedError
	if !errors.As(error(bg), &target) || target.SessionID != "ses_1" {
		t.Fatalf("backgrounded = %#v", bg)
	}
	if n := bg.Notice(); !strings.Contains(n, "ses_1 · my study is in the background") || !strings.Contains(n, "onlybash attach ses_1") {
		t.Fatalf("notice %q", n)
	}
}
