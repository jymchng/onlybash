package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/daemon"
)

// Before `onlybash update` installs another version it saves what a daemon
// that was killed left in the journal, or says why it cannot.
func TestUpdateFoldsTheJournal(t *testing.T) {
	configHome(t)
	m := daemonManager()
	state := filepath.Join(m.Home, "daemon", "state.json")
	write := func(file, journal string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(state), 0o700); err != nil {
			t.Fatal(err)
		}
		for path, text := range map[string]string{state: file, state + ".journal": journal} {
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	const (
		file = `{"version":2,"saved_at":"2026-12-28T10:00:00Z","sessions":[{"id":"ses_1","title":"old"}]}`
		head = `{"version":1,"base":"2026-12-28T10:00:00Z"}` + "\n"
		line = `{"sessions":[{"id":"ses_1","title":"new"}]}` + "\n"
	)
	var out bytes.Buffer
	if err := foldState(t.Context(), m, &out); err != nil || out.Len() > 0 {
		t.Fatalf("nothing there: %v %s", err, &out)
	}
	write(file, head+line)
	if err := m.WriteLock(daemon.Lock{PID: os.Getpid(), StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := foldState(t.Context(), m, &out); err != nil || out.Len() > 0 {
		t.Errorf("a daemon runs: %v %s", err, &out)
	}
	if b, _ := os.ReadFile(state); string(b) != file {
		t.Errorf("the file of a running daemon was changed: %s", b)
	}
	m.RemoveLock(os.Getpid())
	if err := foldState(t.Context(), m, &out); err != nil || !strings.Contains(out.String(), "Saved the last changes") {
		t.Errorf("%v %s", err, &out)
	}
	b, _ := os.ReadFile(state)
	if _, err := os.Stat(state + ".journal"); err == nil || !strings.HasPrefix(string(b), `{"version":1,`) || !strings.Contains(string(b), `"new"`) {
		t.Errorf("%s", b)
	}
	write(file, "{odd\n"+line)
	if err := foldState(t.Context(), m, &out); err == nil || !strings.Contains(err.Error(), "new-state") {
		t.Errorf("damaged: %v", err)
	}
	// The journal of another file is kept, and doctor says so.
	out.Reset()
	write(file, strings.Replace(head, "2026", "2025", 1)+line)
	if err := foldState(t.Context(), m, &out); err != nil || !strings.Contains(out.String(), "is kept as "+state+".journal.other-") {
		t.Errorf("%v %s", err, &out)
	}
	if _, said, _ := run("doctor"); !strings.Contains(said, state+".journal.other-") {
		t.Errorf("doctor: %s", said)
	}
}
