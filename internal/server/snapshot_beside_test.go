//go:build !windows

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// The model reads the prompt while the project's files are being saved, and
// what it then runs waits for that, so a rewind knows what it changed (card #471).
func TestTheModelDoesNotWaitForTheSnapshot(t *testing.T) {
	r, _, turn := newBesideRig(t, "echo made > made.txt")
	task, asked, saved := turn("make a file", nil, nil)
	if !asked || saved {
		t.Errorf("the model was asked: %v, after the files were saved: %v", asked, saved)
	}
	r.want("made.txt", "made\n")
	recs := r.records(task.SessionID)
	if len(recs) != 1 || recs[0].Error != "" || recs[0].Files != 1 || recs[0].Insertions != 1 {
		t.Errorf("records: %+v", recs)
	}
}

// A hook can change files before the model answers, so with hooks the run
// waits first, also when only its own settings have them.
func TestARunWithHooksWaitsForTheSnapshot(t *testing.T) {
	r, open, turn := newBesideRig(t, "echo made > made.txt")
	time.AfterFunc(700*time.Millisecond, open)
	r.srv.ext.localProjects = true
	task, asked, saved := turn("make a file", map[string]string{
		flagKey: `{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"echo hook > hook.txt"}]}]}}`}, nil)
	if !asked || !saved {
		t.Errorf("the model was asked: %v, after the files were saved: %v", asked, saved)
	}
	r.want("hook.txt", "hook\n")
	if recs := r.records(task.SessionID); len(recs) != 1 || recs[0].Files != 2 {
		t.Errorf("the hook's file is not among what the turn changed: %+v", *recs[0])
	}
}

// A run that ends before its first tool call, by an answer or stopped, still
// has its snapshot and leaves nothing behind that waits.
func TestARunWithoutACallLeavesNoSnapshotWaiting(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		var commands []string
		var stop func()
		if stopped {
			commands = []string{"echo made > made.txt"} // it is not made any more
		}
		r, _, turn := newBesideRig(t, commands...)
		if stopped {
			stop = func() { r.srv.executor.Cancel("tsk_r1") }
		}
		task, asked, saved := turn("hello", nil, stop)
		if !asked || saved || stopped != (task.State == core.TaskCancelled) {
			t.Errorf("stopped %v: %s, the model was asked: %v, after the files were saved: %v", stopped, task.State, asked, saved)
		}
		for i := 0; r.srv.executor.Tracked(task.ID); i++ {
			if i > 4000 {
				t.Fatalf("stopped %v: the run never ends", stopped)
			}
			time.Sleep(5 * time.Millisecond)
		}
		stacks := make([]byte, 1<<22)
		if stacks = stacks[:runtime.Stack(stacks, true)]; strings.Contains(string(stacks), "snapshotBeside") {
			t.Errorf("stopped %v: something still waits:\n%s", stopped, stacks)
		}
		if _, err := os.Stat(filepath.Join(r.project, "made.txt")); err == nil {
			t.Errorf("stopped %v: the call was made", stopped)
		}
		if recs := r.records(task.SessionID); len(recs) != 1 {
			t.Errorf("stopped %v: records: %+v", stopped, recs)
		}
	}
}

// newBesideRig has a git that keeps the store's commands until a gate opens:
// by open, 300 ms after the model was first asked, or after 3 s. turn runs a prompt,
// with then called when the model has answered, and reports whether it was
// asked and whether the gate was open by then.
func newBesideRig(t *testing.T, commands ...string) (_ *rewindRig, open func(), turn func(prompt string, meta map[string]string, then func()) (task *core.Task, asked, saved bool)) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	bin, gate := t.TempDir(), filepath.Join(t.TempDir(), "gate")
	script := "#!/bin/sh\ncase \"$1\" in --git-dir=*) n=0; while [ ! -e '" + gate + "' ] && [ $n -lt 150 ]; do n=$((n+1)); sleep 0.02; done; : > '" + gate + "';; esac\nexec '" + git + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r := newRewindRig(t, commands...)
	open = func() { _ = os.WriteFile(gate, nil, 0o600) }
	return r, open, func(prompt string, meta map[string]string, then func()) (*core.Task, bool, bool) {
		asked, saved := false, false
		fake := r.srv.Provider.(*model.Fake)
		fake.StreamChunk = 1
		fake.AfterStream = func() {
			if asked {
				return
			}
			asked = true
			_, err := os.Stat(gate)
			saved = err == nil
			// Long enough for a tool that does not wait to have run.
			time.AfterFunc(300*time.Millisecond, open)
			if then != nil {
				then()
			}
		}
		task := waitTask(t, r.srv, r.start("", prompt, meta))
		return task, asked, saved
	}
}
