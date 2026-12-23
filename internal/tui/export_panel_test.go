package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

func TestExport(t *testing.T) {
	entries := `{"role":"user","content":"say hello"},{"role":"assistant","content":"Hello."}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"entries":[` + entries + `]}`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	t.Chdir(dir)
	dir, _ = os.Getwd() // links resolved
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("PATH", dir) // no clipboard tool
	var sent string
	old := osc52
	osc52 = func(s string) { sent = s }
	t.Cleanup(func() { osc52 = old })

	m := newModel(plainOpts())
	m.width, m.height = 400, 40
	said := func(want string) {
		t.Helper()
		if got := stripANSI(m.history[len(m.history)-1]); !strings.Contains(got, want) {
			t.Fatalf("no %q in %q", want, got)
		}
	}
	shows := func(want string) {
		t.Helper()
		if m.info == nil {
			t.Fatal("closed")
		}
		if got := stripANSI(m.renderInfoSheet(80)); !strings.Contains(got, want) {
			t.Fatalf("no %q in\n%s", want, got)
		}
	}
	run := func(args string) { t.Helper(); cmd := m.execCommandArgs("/export", args); m = runCmds(t, m, cmd) }
	file := func(name, want string) {
		t.Helper()
		if b, _ := os.ReadFile(filepath.Join(dir, name)); !strings.Contains(string(b), want) {
			t.Fatalf("%s: %q", name, b)
		}
	}
	keys := func(ks ...string) {
		t.Helper()
		for _, k := range ks {
			next, cmd := m.Update(keyMsg(k))
			m = runCmds(t, next.(model), cmd)
		}
	}

	run("x")
	said("Nothing to export yet.")
	m.sessionID, m.opts.Client = "ses_1", client.New(srv.URL)
	run("named")
	said("Conversation exported to " + filepath.Join(dir, "named.txt"))
	file("named.txt", "❯ say hello\n\n● Hello.")
	run(`--all "~/a b.md"`)
	file("a b.md", "## User\n\nsay hello")
	run("named.txt")
	said("is already there and was not changed. Type /export")
	run("no/x.txt")
	said("Export failed: there is no folder " + filepath.Join(dir, "no"))

	run("")
	shows("❯ 1. Copy to the clipboard")
	keys("a")
	shows("Long tool results: whole")
	keys("enter")
	said("sent to your terminal's clipboard")
	if !strings.Contains(sent, "say hello") {
		t.Fatalf("clipboard %q", sent)
	}

	run("")
	keys("down", "enter")
	shows("conversation-")
	keys("ctrl+u", "enter")
	shows("the file needs a name")
	keys("n", "o", "/", "x", "enter")
	shows("there is no folder")
	keys("ctrl+u", "n", "a", "m", "e", "d", "enter")
	shows("already there. Replace it?")
	entries = `{"role":"user","content":"second"}`
	keys("n")
	shows("named▏")
	file("named.txt", "say hello")
	keys("enter", "y")
	said("Conversation exported to")
	file("named.txt", "❯ second")

	entries = ""
	run("empty.txt")
	said("Export failed: this conversation is empty")
	entries = `{"role":"user","content":"x"}`
	m.running = true // its animation ticks for ever: only the export's message
	next, _ := m.Update(m.execCommandArgs("/export", "busy.txt")())
	m = next.(model)
	said("The running turn is not complete in it.")
}
