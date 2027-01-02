package ownshell

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/shell"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Arg {
		if n, err := strconv.ParseInt(os.Getenv("TEST_RECORD_MOST"), 10, 64); err == nil {
			recordMost = n
		}
		os.Exit(Main(os.Args[2:]))
	}
	os.Exit(m.Run())
}

func begin(t *testing.T, home, line string, env ...string) *Run {
	t.Helper()
	r, err := Start(home, shell.Path(), line, t.TempDir(), append(os.Environ(), env...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Stop() })
	return r
}

func follow(t *testing.T, r *Run) (stdout, stderr string, end End) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var out, errOut bytes.Buffer
	end, err := r.Follow(ctx, &out, &errOut)
	if err != nil {
		t.Fatalf("%v; so far %q %q", err, out.String(), errOut.String())
	}
	return strings.ReplaceAll(out.String(), "\r", ""), strings.ReplaceAll(errOut.String(), "\r", ""), end
}

func left(t *testing.T, home string) []os.DirEntry {
	t.Helper()
	all, err := os.ReadDir(filepath.Join(home, Folder))
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func TestACommandAndItsEnd(t *testing.T) {
	t.Parallel()
	if shell.IsCmd(shell.Path()) {
		t.Skip("a line for sh")
	}
	home := t.TempDir()
	r := begin(t, home, `echo "$MINE"; echo wrong >&2; exit 3`, "MINE=from here")
	out, errOut, end := follow(t, r)
	if out != "from here\n" || errOut != "wrong\n" || end != (End{Code: 3}) {
		t.Errorf("%q %q %+v", out, errOut, end)
	}
	r.Close()
	if all := left(t, home); len(all) != 0 {
		t.Errorf("left: %v", all)
	}
}

// The second owner sees all from the beginning, and the command does not
// notice the change.
func TestACommandChangesHands(t *testing.T) {
	t.Parallel()
	if shell.IsCmd(shell.Path()) {
		t.Skip("a line for sh")
	}
	home, mark := t.TempDir(), filepath.Join(t.TempDir(), "go")
	r := begin(t, home, `echo one; while [ ! -e '`+filepath.ToSlash(mark)+`' ]; do sleep 0.1; done; echo two`)
	if _, err := Take(home, r.ID); !errors.Is(err, ErrGone) {
		t.Fatalf("taken from an owner that offers nothing: %v", err)
	}
	if err := r.Offer(); err != nil {
		t.Fatal(err)
	}
	if !r.Retake() {
		t.Fatal("nobody has it, and it cannot be taken back")
	}
	if err := r.Offer(); err != nil {
		t.Fatal(err)
	}
	next, err := Take(home, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Retake() {
		t.Error("taken back from the next owner")
	}
	time.Sleep(2 * looksAlone * lookEvery) // longer than it may be alone
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _, end := follow(t, next); out != "one\ntwo\n" || end != (End{}) || next.Command != r.Command {
		t.Errorf("%q %+v %q", out, end, next.Command)
	}
	next.Close()
	eventually(t, "the folder stays", func() bool { return len(left(t, home)) == 0 })
}

func TestTakeWantsACommand(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "elsewhere"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "elsewhere", specFile), []byte(`{"command":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", ".", "../elsewhere", "0123456789abcdef", "0123456789ABCDEF", home} {
		if _, err := Take(home, id); !errors.Is(err, ErrGone) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// beats is a line whose child writes to a file again and again.
func beats(file string) string {
	return `(while :; do echo beat >> '` + filepath.ToSlash(file) + `'; sleep 0.1; done) & echo up; wait`
}

func size(file string) int64 {
	info, err := os.Stat(file)
	if err != nil {
		return 0
	}
	return info.Size()
}

func quiet(t *testing.T, file string) {
	t.Helper()
	eventually(t, "what the command started goes on", func() bool {
		was := size(file)
		time.Sleep(500 * time.Millisecond)
		return size(file) == was
	})
}

func TestStopEndsWhatItStarted(t *testing.T) {
	t.Parallel()
	if shell.IsCmd(shell.Path()) {
		t.Skip("a line for sh")
	}
	file := filepath.Join(t.TempDir(), "beats")
	r := begin(t, t.TempDir(), beats(file))
	eventually(t, "it never ran", func() bool { return size(file) > 0 })
	r.Stop()
	if out, _, end := follow(t, r); out != "up\n" || !end.Stopped {
		t.Errorf("%q %+v", out, end)
	}
	quiet(t, file)
	r.Close()
}

// The terminal or the daemon died: nobody could see or stop the command.
func TestACommandEndsWithItsOwner(t *testing.T) {
	t.Parallel()
	if shell.IsCmd(shell.Path()) {
		t.Skip("a line for sh")
	}
	home, file := t.TempDir(), filepath.Join(t.TempDir(), "beats")
	r := begin(t, home, beats(file))
	eventually(t, "it never ran", func() bool { return size(file) > 0 })
	r.release()
	quiet(t, file)
	eventually(t, "the folder stays", func() bool { return len(left(t, home)) == 0 })
}

func TestTheRecordHasALimit(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a line for sh")
	}
	r := begin(t, t.TempDir(), `head -c 1000000 /dev/zero | tr '\0' x; echo; echo late; exit 4`, "TEST_RECORD_MOST=200000")
	out, errOut, end := follow(t, r)
	if len(out) < 100000 || len(out) > 300000 || strings.Contains(out, "late") || !strings.Contains(errOut, "output cut at") || end.Code != 4 {
		t.Errorf("%d bytes, %q, %+v", len(out), errOut, end)
	}
	r.Close()
}

func TestAKeeperThatIsKilled(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("finds the process in /proc")
	}
	r := begin(t, t.TempDir(), "sleep 2")
	eventually(t, "no keeper", func() bool {
		all, _ := filepath.Glob("/proc/[0-9]*/cmdline")
		for _, f := range all {
			if line, _ := os.ReadFile(f); strings.Contains(string(line), Arg+"\x00"+r.dir) {
				pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(f)))
				p, _ := os.FindProcess(pid)
				return p.Kill() == nil
			}
		}
		return false
	})
	if _, err := r.Follow(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "ended before it did") {
		t.Errorf("%v", err)
	}
	r.Close()
}
