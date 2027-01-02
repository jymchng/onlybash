package ownshell

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	if len(os.Args) > 2 && os.Args[1] == testOwner {
		owner(os.Args[2:])
	}
	os.Exit(m.Run())
}

const testOwner = "__test-owner"

// owner is a terminal ("start", home, line) or a daemon ("take", home, id) that
// holds a command until it is killed.
func owner(args []string) {
	var r *Run
	var err error
	if args[0] == "start" {
		r, err = Start(args[1], shell.Path(), args[2], "", os.Environ())
	} else {
		r, err = Take(args[1], args[2])
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("has", r.ID)
	time.Sleep(time.Minute)
	os.Exit(1)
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
	r.release() // as when its owner died
	if _, err := Take(home, r.ID); !errors.Is(err, ErrGone) {
		t.Fatalf("taken, and nobody offered it: %v", err)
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

// The same with a process that is killed, as in a crash, and nothing of its own
// runs any more: first as the terminal that started the command, then as the
// daemon that took it over.
func TestACrashOfTheOwnerEndsTheCommand(t *testing.T) {
	t.Parallel()
	if shell.IsCmd(shell.Path()) {
		t.Skip("a line for sh")
	}
	for _, who := range []string{"start", "take"} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			home, file := t.TempDir(), filepath.Join(t.TempDir(), "beats")
			arg := beats(file)
			if who == "take" {
				r := begin(t, home, arg)
				if err := r.Offer(); err != nil {
					t.Fatal(err)
				}
				arg = r.ID
			}
			cmd := exec.Command(os.Args[0], testOwner, who, home, arg)
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			line, _ := bufio.NewReader(out).ReadString('\n')
			if !strings.HasPrefix(line, "has ") {
				t.Errorf("it says %q", line)
			}
			eventually(t, "it never ran", func() bool { return size(file) > 0 })
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			quiet(t, file)
			eventually(t, "the folder stays", func() bool { return len(left(t, home)) == 0 })
		})
	}
}

// Nobody but the person reads what the command printed.
func TestOnlyThePersonReadsTheFolder(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the folder has the rights of the home folder there")
	}
	home := t.TempDir()
	r := begin(t, home, "sleep 30")
	eventually(t, "no keeper", func() bool { _, err := os.Stat(r.path(keeperFile)); return err == nil })
	if err := r.Offer(); err != nil {
		t.Fatal(err)
	}
	r.Stop()
	n := 0
	err := filepath.WalkDir(filepath.Join(home, Folder), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // it goes when it has ended
		}
		if info, err := d.Info(); err == nil {
			if n++; info.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s has %v", path, info.Mode())
			}
		}
		return nil
	})
	if err != nil || n < 7 {
		t.Errorf("%d files, %v", n, err)
	}
}

// What the file says does not decide what runs.
func TestTheKeeperReadsNoCommandFromAFile(t *testing.T) {
	t.Parallel()
	home, mark := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	dir := filepath.Join(home, Folder, "0123456789abcdef")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	spec, _ := json.Marshal(Spec{Command: "echo x > '" + filepath.ToSlash(mark) + "'", Shell: shell.Path()})
	for name, data := range map[string][]byte{specFile: spec, recordFile: nil, ownerFile: nil, offerFile: nil} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := exec.Command(os.Args[0], Arg, dir).Run(); err == nil {
		t.Error("the keeper runs without a command from its parent")
	}
	if size(mark) > 0 {
		t.Error("the command of the file ran")
	}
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
