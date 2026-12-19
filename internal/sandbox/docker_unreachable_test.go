//go:build !windows

package sandbox

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker is a docker CLI that prints msg to stderr and exits with code.
func fakeDocker(t *testing.T, msg string, code string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "docker")
	script := "#!/bin/sh\necho '" + msg + "' >&2\nexit " + code + "\n"
	// Written by a child process: a write descriptor held here could be
	// inherited by another parallel test's fork, and exec would then fail
	// with "text file busy" (ETXTBSY).
	cmd := exec.Command("/bin/sh", "-c", `cat > "$1" && chmod 755 "$1"`, "sh", bin)
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("write fake docker: %v %s", err, out)
	}
	return bin
}

// A docker CLI that cannot reach its daemon is an executor failure, not a
// command that exited 1 (seen with a socket the user may not open).
func TestDockerExecReportsUnreachableDaemon(t *testing.T) {
	t.Parallel()
	for _, msg := range []string{
		"permission denied while trying to connect to the docker API at unix:///var/run/docker.sock",
		"Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?",
	} {
		d := &Docker{root: t.TempDir(), image: "x", bin: fakeDocker(t, msg, "1"), procs: map[int]*exec.Cmd{}}
		_, err := d.Exec(context.Background(), ExecRequest{Command: "echo hello"})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%q: err = %v, want ErrUnavailable", msg, err)
		}
	}
	// A command that really fails inside the container keeps its exit code.
	d := &Docker{root: t.TempDir(), image: "x", bin: fakeDocker(t, "grep: no such file", "2"), procs: map[int]*exec.Cmd{}}
	res, err := d.Exec(context.Background(), ExecRequest{Command: "grep x nofile"})
	if err != nil || res.ExitCode != 2 {
		t.Fatalf("command failure: res %+v err %v", res, err)
	}
}
