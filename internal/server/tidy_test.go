//go:build unix

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #493: what killed processes leave does not add up over the months, and
// nothing that a person or an agent made goes with it.
func TestTidy(t *testing.T) {
	home, tmp := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("ONLYBASH_SOCKET_DIR", filepath.Join(home, "socks"))
	now := time.Now()
	put := func(name string, age time.Duration) string {
		t.Helper()
		path := filepath.Join(home, name)
		if strings.HasPrefix(name, "TMP/") {
			path = filepath.Join(tmp, strings.TrimPrefix(name, "TMP/"))
		}
		dir := strings.HasSuffix(name, "/")
		if dir {
			mustMake(t, os.MkdirAll(path, 0o700))
		} else {
			mustMake(t, os.MkdirAll(filepath.Dir(path), 0o700))
			mustMake(t, os.WriteFile(path, []byte("x"), 0o600))
		}
		mustMake(t, os.Chtimes(path, now.Add(-age), now.Add(-age)))
		return filepath.Clean(path)
	}
	const day = 24 * time.Hour
	var gone, stays []string
	for _, name := range []string{
		"daemon/.state-123.tmp", ".settings.json-9.tmp", ".history-55.jsonl", "cleanup.json.77.tmp",
		"sessions/ses_a/memory/.transcript-1.tmp", "sessions/ses_a/images/.image-2.tmp", "sessions/ses_a/artifact/.artifact-3.tmp",
		"projects/p/memory/.memory-12", "tasks/ses_a/.tasks.json-4.tmp", "sandbox/.sandbox-probe-8/", "snapshots/room-3.tmp", "snapshots/k/ignore-7/",
		"bundles/0123456789abcdef.bundle",
	} {
		gone = append(gone, put(name, 2*day))
		stays = append(stays, put(strings.NewReplacer("ses_a", "ses_b", ".tmp", "0.tmp", ".jsonl", "0.jsonl", "-12", "-120", "-8/", "-80/", "-7/", "-70/", "cdef", "cdee").Replace(name), time.Hour)) // may still be written
	}
	for _, name := range []string{"TMP/onlybash-workflow-12/", "TMP/onlybash-bundle-3/", "TMP/ob-probe-4/"} {
		gone = append(gone, put(name, 8*day))
	}
	for _, name := range []string{
		"daemon/state.json", "daemon/state.json.last", "daemon/state.json.bad-20260101T000000", "daemon/spending.jsonl", "settings.json",
		"sessions/ses_a/workspace/.mine-1.tmp", "sessions/ses_a/memory/transcript.json", "sessions/ses_a/events.jsonl", "projects/p/memory/note.md",
		"TMP/onlybash-copy-5.md", "TMP/onlybash-memory-5.md", "TMP/other-1/", "workspaces/clone-1/",
	} {
		stays = append(stays, put(name, 400*day))
	}
	for i := range 25 { // of --debug: the newest 20 stay
		name := put("debug/202601"+string(rune('a'+i))+".log", 100*day)
		if i < 5 {
			gone = append(gone, name)
		} else {
			stays = append(stays, name)
		}
	}
	srv := crashServer(t, home, answers(0), nil)
	srv.tidy(t.Context(), now)
	for _, p := range gone {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range stays {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s is gone", p)
		}
	}
}

func mustMake(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The daemon's log keeps its end and does not grow without limit, while the
// daemon goes on writing to it.
func TestBoundLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	mustMake(t, err)
	defer f.Close()
	write := func(s string) {
		_, err := f.WriteString(s)
		mustMake(t, err)
	}
	write(strings.Repeat("a", 90) + "0123456789")
	mustMake(t, boundLog(path, 100))
	if b, _ := os.ReadFile(path); len(b) != 100 {
		t.Fatal("cut too early")
	}
	write("the end")
	mustMake(t, boundLog(path, 10))
	write("next")
	if b, _ := os.ReadFile(path); string(b) != "next" {
		t.Errorf("the log: %q", b)
	}
	if b, _ := os.ReadFile(path + ".1"); string(b) != "789the end" {
		t.Errorf("kept: %q", b)
	}
}

// A subagent that a kill cut short leaves its worktree only when something is in it.
func TestWorktreesOfCutSubagents(t *testing.T) {
	repo := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run(repo, "init", "-q")
	run(repo, "commit", "-q", "--allow-empty", "-m", "one")
	e := &Executor{}
	var cut []*core.Task
	trees := map[string]string{}
	for _, name := range []string{"empty000", "changed0", "commit00", "another0"} {
		w, err := addWorktree(t.Context(), repo, "agent-"+name, ownBranch("agent-"+name))
		mustMake(t, err)
		trees[name] = w.Path
		id := "tsk_" + name
		if name == "another0" { // it worked in the tree of somebody else
			id = "tsk_somebody"
		}
		cut = append(cut, &core.Task{ID: id, ParentTaskID: "tsk_main", Metadata: map[string]string{"worktree": w.Path, "worktree_branch": w.Branch}})
	}
	mustMake(t, os.WriteFile(filepath.Join(trees["changed0"], "new.txt"), []byte("x"), 0o600))
	run(trees["commit00"], "commit", "-q", "--allow-empty", "-m", "two")
	e.dropCutTrees(t.Context(), cut)
	for name, path := range trees {
		if _, err := os.Stat(path); (err == nil) != (name != "empty000") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
