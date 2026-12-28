//go:build !windows

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// The model reads the prompt while the project's files are being saved, and
// what it then runs waits for that, so a rewind knows what it changed (card #471).
func TestTheModelDoesNotWaitForTheSnapshot(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	// A git that keeps the store's commands until gate is there, or 3 s.
	bin, gate := t.TempDir(), filepath.Join(t.TempDir(), "gate")
	script := "#!/bin/sh\ncase \"$1\" in --git-dir=*) n=0; while [ ! -e '" + gate + "' ] && [ $n -lt 150 ]; do n=$((n+1)); sleep 0.02; done; : > '" + gate + "';; esac\nexec '" + git + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r := newRewindRig(t, "echo made > made.txt")
	fake := r.srv.Provider.(*model.Fake)
	fake.StreamChunk = 1
	asked, saved := false, false
	fake.AfterStream = func() {
		if asked {
			return
		}
		asked = true
		_, err := os.Stat(gate)
		saved = err == nil
		// Long enough for a tool that does not wait to have run.
		time.AfterFunc(300*time.Millisecond, func() { _ = os.WriteFile(gate, nil, 0o600) })
	}
	task := r.turn("", "make a file")
	if !asked || saved {
		t.Errorf("the model was asked: %v, after the files were saved: %v", asked, saved)
	}
	r.want("made.txt", "made\n")
	recs := r.records(task.SessionID)
	if len(recs) != 1 || recs[0].Error != "" || recs[0].Files != 1 || recs[0].Insertions != 1 {
		t.Errorf("records: %+v", recs)
	}
}
