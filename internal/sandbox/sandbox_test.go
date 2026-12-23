package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/steadytest"
)

func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return dir
}

func TestResolvePath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "inside")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		rel     string
		wantErr bool
	}{
		{"plain", "file.txt", false},
		{"nested", "a/b/c.txt", false},
		{"dot", ".", false},
		{"dotdot prefix is fine", "a/../b", false},
		{"escape", "../evil", true},
		{"deep escape", "a/../../evil", true},
		{"absolute", "/etc/passwd", true},
		{"symlink escape", "escape/secret", true},
		{"symlink inside", "inside/file", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolvePath(root, tc.rel)
			if tc.wantErr {
				if !errors.Is(err, ErrDenied) {
					t.Fatalf("ResolvePath(%q) = %q, %v; want ErrDenied", tc.rel, got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolvePath(%q): %v", tc.rel, err)
			}
			if !withinWorkspace(filepath.Clean(root), got) {
				t.Fatalf("resolved %q outside root", got)
			}
		})
	}

	if _, err := ResolvePath("", "x"); err == nil {
		t.Fatal("empty root should fail")
	}
}

func TestLocalExec(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	tests := []struct {
		name     string
		req      ExecRequest
		wantOut  string
		wantCode int
		wantErr  error
	}{
		{
			name:     "stdout and exit 0",
			req:      ExecRequest{Command: "echo hello"},
			wantOut:  "hello\n",
			wantCode: 0,
		},
		{
			name:     "nonzero exit",
			req:      ExecRequest{Command: "exit 3"},
			wantCode: 3,
		},
		{
			name:     "stderr",
			req:      ExecRequest{Command: "echo oops >&2"},
			wantCode: 0,
		},
		{
			name:     "stdin",
			req:      ExecRequest{Command: "cat", Stdin: "piped"},
			wantOut:  "piped",
			wantCode: 0,
		},
		{
			name:     "outside working directory is denied",
			req:      ExecRequest{Command: "pwd", Dir: "/etc"},
			wantErr:  ErrDenied,
			wantCode: 0,
		},
		{
			name:     "relative traversal stays in workspace",
			req:      ExecRequest{Command: "cat ../../etc/passwd"},
			wantCode: 1, // resolved inside the workspace, so the file is absent
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := l.Exec(context.Background(), tc.req)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("exec: %v", err)
			}
			if tc.wantOut != "" && res.Stdout != tc.wantOut {
				t.Fatalf("stdout = %q, want %q", res.Stdout, tc.wantOut)
			}
			if res.ExitCode != tc.wantCode {
				t.Fatalf("exit = %d, want %d", res.ExitCode, tc.wantCode)
			}
		})
	}
}

func TestLocalWorkingDirectory(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	res, err := l.Exec(context.Background(), ExecRequest{Command: "pwd", Dir: "sub"})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(ws, "sub"))
	if runtime.GOOS == "windows" {
		want = "/sub" // Git Bash has its own names for the folders above
	}
	if got := strings.TrimSpace(res.Stdout); got != want && (runtime.GOOS != "windows" || !strings.HasSuffix(got, want)) {
		t.Fatalf("pwd = %q", res.Stdout)
	}

	if _, err := l.Exec(context.Background(), ExecRequest{Command: "pwd", Dir: "/etc"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("absolute outside dir = %v, want ErrDenied", err)
	}
	if _, err := l.Exec(context.Background(), ExecRequest{Command: "pwd", Dir: "../x"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("escape dir = %v, want ErrDenied", err)
	}

	// AllowHostFS lifts the confinement for the working directory.
	open := NewLocal(Policy{Workspace: ws, AllowHostFS: true})
	t.Cleanup(func() { _ = open.Close() })
	if _, err := open.Exec(context.Background(), ExecRequest{Command: "pwd", Dir: t.TempDir()}); err != nil {
		t.Fatalf("AllowHostFS dir: %v", err)
	}
}

func TestLocalPathConfinement(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	allowed := []string{
		"echo hi",
		"ls -la /usr/bin/env",
	}
	// A path equal to the workspace is allowed.
	allowed = append(allowed, "ls "+ws)

	for _, cmd := range allowed {
		if _, err := l.Exec(context.Background(), ExecRequest{Command: cmd}); errors.Is(err, ErrDenied) {
			t.Fatalf("command %q unexpectedly denied", cmd)
		}
	}

	// The command path scan is gone: absolute paths outside the workspace are
	// allowed in bash commands.
	allowed = append(allowed,
		"cat /etc/passwd",
		"cat /root/.ssh/id_rsa",
		"cp /var/lib/secret x",
	)
	for _, cmd := range allowed {
		if _, err := l.Exec(context.Background(), ExecRequest{Command: cmd}); errors.Is(err, ErrDenied) {
			t.Fatalf("command %q unexpectedly denied", cmd)
		}
	}

	// The working directory is still confined unless AllowHostFS is set.
	if _, err := l.Exec(context.Background(), ExecRequest{Command: "pwd", Dir: "/etc"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("outside dir = %v, want ErrDenied", err)
	}
	open := NewLocal(Policy{Workspace: ws, AllowHostFS: true})
	t.Cleanup(func() { _ = open.Close() })
	if _, err := open.Exec(context.Background(), ExecRequest{Command: "pwd", Dir: t.TempDir()}); err != nil {
		t.Fatalf("AllowHostFS dir: %v", err)
	}
}

func TestLocalTimeoutKillsProcessGroup(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	steadytest.Within(t, "a timeout of 100 ms", 5*time.Second, func() {
		res, err := l.Exec(context.Background(), ExecRequest{
			Command: "sleep 30",
			Timeout: 100 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("exec: %v", err)
		}
		if !res.TimedOut {
			t.Fatal("expected TimedOut")
		}
		if res.ExitCode != -1 {
			t.Fatalf("exit = %d, want -1", res.ExitCode)
		}
	})
}

func TestLocalContextCancellation(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	p := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = p.Close() })

	// An explicit request timeout is reported as TimedOut, not as an error.
	// A parent-context deadline is also a timeout of the command.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	res, err := p.Exec(ctx, ExecRequest{Command: "sleep 30"})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if !res.TimedOut {
		t.Fatal("expected TimedOut when the parent context expires")
	}

	// A cancellation observed before starting must surface as an error.
	cancelled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := p.Exec(cancelled, ExecRequest{Command: "echo hi"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled ctx = %v, want context.Canceled", err)
	}
}

func TestLocalOutputCap(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	res, err := l.Exec(context.Background(), ExecRequest{
		Command:   "printf 'abcdefghij'",
		MaxOutput: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	// PRD-046: the start and the end survive the cap, with the gap counted.
	if res.Stdout != "ab\n... [6 bytes omitted] ...\nij" {
		t.Fatalf("stdout = %q, want head and tail", res.Stdout)
	}
	if !res.Truncated {
		t.Fatal("expected Truncated")
	}
}

func TestLocalEnvAllowList(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws, AllowedEnv: []string{"ONLYBASH_TEST_VAR"}})
	t.Cleanup(func() { _ = l.Close() })

	res, err := l.Exec(context.Background(), ExecRequest{
		Command: "printf '%s' \"$ONLYBASH_TEST_VAR\"",
		Env:     map[string]string{"ONLYBASH_TEST_VAR": "visible", "SECRET": "hidden"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stdout != "visible" {
		t.Fatalf("allow-listed var = %q", res.Stdout)
	}

	res, err = l.Exec(context.Background(), ExecRequest{
		Command: "printf '%s' \"$SECRET\"",
		Env:     map[string]string{"SECRET": "hidden"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stdout != "" {
		t.Fatalf("non-allow-listed var leaked: %q", res.Stdout)
	}
}

func TestLocalInheritedHostEnvNotLeaked(t *testing.T) {
	t.Setenv("ONLYBASH_HOST_SECRET", "topsecret")
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	res, err := l.Exec(context.Background(), ExecRequest{Command: "printf '%s' \"$ONLYBASH_HOST_SECRET\""})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stdout != "" {
		t.Fatalf("host env leaked: %q", res.Stdout)
	}
}

func TestLocalBackground(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	res, err := l.Exec(context.Background(), ExecRequest{Command: "sleep 30", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.PID <= 0 {
		t.Fatalf("pid = %d", res.PID)
	}
}

func TestLocalFileIO(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	t.Cleanup(func() { _ = l.Close() })

	ctx := context.Background()
	if err := l.WriteFile(ctx, "nested/file.txt", []byte("hello")); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := l.ReadFile(ctx, "nested/file.txt")
	if err != nil || string(got) != "hello" {
		t.Fatalf("read = %q, %v", got, err)
	}
	if err := l.WriteFile(ctx, "../escape.txt", []byte("x")); !errors.Is(err, ErrDenied) {
		t.Fatalf("escape write = %v, want ErrDenied", err)
	}
	if _, err := l.ReadFile(ctx, "../escape.txt"); !errors.Is(err, ErrDenied) {
		t.Fatalf("escape read = %v, want ErrDenied", err)
	}
	if _, err := l.ReadFile(ctx, "missing.txt"); err == nil {
		t.Fatal("expected error reading a missing file")
	}
}

func TestLocalClose(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	l := NewLocal(Policy{Workspace: ws})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := l.Exec(context.Background(), ExecRequest{Command: "echo hi"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("exec after close = %v, want ErrDenied", err)
	}
	if err := l.WriteFile(context.Background(), "x", nil); !errors.Is(err, ErrDenied) {
		t.Fatalf("write after close = %v, want ErrDenied", err)
	}
}

func TestLocalEmptyCommand(t *testing.T) {
	t.Parallel()
	l := NewLocal(Policy{Workspace: t.TempDir()})
	t.Cleanup(func() { _ = l.Close() })
	if _, err := l.Exec(context.Background(), ExecRequest{Command: "   "}); !errors.Is(err, ErrDenied) {
		t.Fatalf("empty command = %v, want ErrDenied", err)
	}
}

func TestNoop(t *testing.T) {
	t.Parallel()
	n := NewNoop()
	ctx := context.Background()
	if n.Name() != "none" {
		t.Fatalf("name = %q", n.Name())
	}
	if _, err := n.Exec(ctx, ExecRequest{Command: "echo hi"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("exec = %v", err)
	}
	if err := n.WriteFile(ctx, "x", nil); !errors.Is(err, ErrDenied) {
		t.Fatalf("write = %v", err)
	}
	if _, err := n.ReadFile(ctx, "x"); !errors.Is(err, ErrDenied) {
		t.Fatalf("read = %v", err)
	}
	if err := n.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestDockerConstructor(t *testing.T) {
	t.Parallel()
	if _, err := NewDocker(Policy{}); err == nil {
		t.Fatal("expected error without workspace")
	}
}

func TestDockerRunArgs(t *testing.T) {
	t.Parallel()
	d := &Docker{
		policy: Policy{
			Workspace:   "/tmp/ws",
			CPULimit:    "2",
			MemoryLimit: "1g",
			PidsLimit:   64,
			AllowedEnv:  []string{"FOO"},
			Config:      core.SandboxConfig{Image: "busybox"},
		},
		root:  "/tmp/ws",
		image: "busybox",
	}
	args := d.runArgs("/workspace", ExecRequest{
		Command: "echo hi",
		Env:     map[string]string{"FOO": "bar", "SECRET": "no"},
	})
	joined := strings.Join(args, " ")
	checks := []string{
		"run --rm -i",
		"-v /tmp/ws:/workspace",
		"-w /workspace",
		"--network none",
		"--cpus 2",
		"--memory 1g",
		"--pids-limit 64",
		"-e FOO=bar",
		"busybox /bin/sh -c echo hi",
	}
	for _, want := range checks {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "SECRET") {
		t.Fatalf("non-allow-listed env leaked: %q", joined)
	}

	// Network enabled omits --network none.
	d.policy.Network = true
	if strings.Contains(strings.Join(d.runArgs("/workspace", ExecRequest{Command: "true"}), " "), "--network") {
		t.Fatal("network flag present while network allowed")
	}
}

func TestDockerExecSkipsWhenUnavailable(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Docker may run Windows containers here")
	}
	d, err := NewDocker(Policy{Workspace: t.TempDir()})
	if err != nil {
		t.Skip("docker unavailable:", err)
	}
	t.Cleanup(func() { _ = d.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Exec would fetch a missing image, and tests do not use the network.
	if out, err := exec.CommandContext(ctx, "docker", "image", "inspect", DefaultDockerImage).CombinedOutput(); err != nil {
		t.Skipf("no image %s here: %v: %s", DefaultDockerImage, err, out)
	}
	res, err := d.Exec(ctx, ExecRequest{Command: "echo hello"})
	if err != nil {
		// A daemon may be missing even when the CLI exists; that is not a test
		// failure for an offline environment.
		t.Skip("docker daemon unavailable:", err)
	}
	if !strings.Contains(res.Stdout, "hello") {
		t.Fatalf("%+v", res)
	}
}

// TestLocalAllowsHostPathsInCommands confirms the local executor no longer
// scans command arguments for paths outside the workspace, while an outside
// working directory is still refused without AllowHostFS.
func TestLocalAllowsHostPathsInCommands(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	ex := NewLocal(Policy{Workspace: ws, AllowedEnv: []string{"PATH"}})
	defer func() { _ = ex.Close() }()

	// The host path is allowed to be referenced (cat may fail if the file is
	// absent, but it must not be denied by the sandbox).
	if _, err := ex.Exec(context.Background(), ExecRequest{Command: "cat /etc/hostname"}); errors.Is(err, ErrDenied) {
		t.Fatalf("host path command denied: %v", err)
	}
	if _, err := ex.Exec(context.Background(), ExecRequest{Command: "ls", Dir: "/etc"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("outside dir = %v, want ErrDenied", err)
	}
}

// PRD-046 S46-3: head, tail and omitted count are exact for writes that
// straddle the boundaries, compared with a naive reference.
func TestCappedBufferHeadTail(t *testing.T) {
	t.Parallel()
	for _, limit := range []int64{1, 2, 7, 64} {
		for _, chunk := range []int{1, 3, 10, 100} {
			c := newCappedBuffer(limit)
			var all []byte
			for i := 0; i < 50; i++ {
				p := make([]byte, chunk)
				for j := range p {
					p[j] = byte('a' + (i*chunk+j)%26)
				}
				all = append(all, p...)
				_, _ = c.Write(p)
			}
			h := int(limit / 2)
			tl := int(limit) - h
			want := string(all)
			if len(all) > int(limit) {
				want = string(all[:h]) + fmt.Sprintf("\n... [%d bytes omitted] ...\n", len(all)-int(limit)) + string(all[len(all)-tl:])
			}
			if got := c.String(); got != want {
				t.Fatalf("limit %d chunk %d:\n got %q\nwant %q", limit, chunk, got, want)
			}
		}
	}
}

// Without a sandbox to narrow, a read-only command must not run at all.
func TestLocalReadOnlyNeedsSandbox(t *testing.T) {
	l := NewLocal(Policy{Workspace: t.TempDir()})
	if _, err := l.Exec(context.Background(), ExecRequest{Command: "true", ReadOnly: true}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}
