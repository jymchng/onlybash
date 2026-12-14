package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Defaults applied by the local executor when the request does not specify a
// value or the policy leaves them empty.
const (
	defaultTimeout    = 30 * time.Second
	defaultMaxOutput  = 64 * 1024
	defaultAllowEnv   = "PATH"
	defaultPathPrefix = "PATH=/usr/local/bin:/usr/bin:/bin:/usr/local/sbin:/usr/sbin:/sbin"
)

// Local runs commands as child processes on the host. It uses a process group
// so that a timeout kills grandchildren, caps captured output and confines
// the working directory to the workspace unless the policy allows host
// filesystem access.
type Local struct {
	policy Policy
	root   string
	env    map[string]bool

	mu     sync.Mutex
	closed bool
	pids   []int
}

// Compile-time assertion that Local satisfies Executor.
var _ Executor = (*Local)(nil)

// NewLocal returns a local-process executor governed by p.
func NewLocal(p Policy) *Local {
	root := p.Workspace
	if root != "" {
		if abs, err := filepath.Abs(root); err == nil {
			root = filepath.Clean(abs)
		}
	}
	allowed := make(map[string]bool)
	for _, name := range p.AllowedEnv {
		allowed[strings.TrimSpace(name)] = true
	}
	allowed[defaultAllowEnv] = true
	return &Local{policy: p, root: root, env: allowed}
}

// Name identifies the backend.
func (l *Local) Name() string { return "local" }

// Exec runs req.Command through /bin/sh -c inside the workspace.
func (l *Local) Exec(ctx context.Context, req ExecRequest) (*ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, fmt.Errorf("local executor closed: %w", ErrDenied)
	}
	l.mu.Unlock()

	if strings.TrimSpace(req.Command) == "" {
		return nil, fmt.Errorf("empty command: %w", ErrDenied)
	}
	dir, err := l.resolveDir(req.Dir)
	if err != nil {
		return nil, err
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	maxOut := req.MaxOutput
	if maxOut <= 0 {
		maxOut = defaultMaxOutput
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, shellPath, shellArg(), req.Command)
	cmd.Dir = dir
	cmd.Env = l.buildEnv(req.Env)
	cmd.Stdin = strings.NewReader(req.Stdin)
	stdout := newCappedBuffer(maxOut)
	stderr := newCappedBuffer(maxOut)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if req.Output != nil {
		cmd.Stdout = io.MultiWriter(stdout, req.Output)
		cmd.Stderr = io.MultiWriter(stderr, req.Output)
	}
	setProcessGroup(cmd)
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Kill the whole process group so children die with the shell.
		return killProcessGroup(cmd.Process.Pid)
	}
	cmd.WaitDelay = 2 * time.Second

	started := time.Now()
	if req.Background {
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("start background command: %w", err)
		}
		pid := cmd.Process.Pid
		l.track(pid)
		_ = cmd.Process.Release()
		return &ExecResult{PID: pid, Duration: time.Since(started)}, nil
	}

	err = cmd.Run()
	duration := time.Since(started)
	result := &ExecResult{
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		Duration:  duration,
		Truncated: stdout.truncated || stderr.truncated,
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		result.TimedOut = true
		result.ExitCode = -1
		return result, nil
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		return result, fmt.Errorf("run command: %w", err)
	}
	result.ExitCode = 0
	return result, nil
}

// WriteFile writes data beneath the workspace, creating parent directories.
func (l *Local) WriteFile(ctx context.Context, relPath string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	closed := l.closed
	l.mu.Unlock()
	if closed {
		return fmt.Errorf("local executor closed: %w", ErrDenied)
	}
	target, err := ResolvePath(l.root, relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("write file: mkdir: %w", err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	return nil
}

// ReadFile reads a file beneath the workspace.
func (l *Local) ReadFile(ctx context.Context, relPath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := ResolvePath(l.root, relPath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	return data, nil
}

// Close kills tracked background processes and marks the executor closed.
func (l *Local) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	for _, pid := range l.pids {
		_ = killProcessGroup(pid)
	}
	l.pids = nil
	return nil
}

func (l *Local) track(pid int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pids = append(l.pids, pid)
}

// resolveDir maps req.Dir to an absolute directory inside the workspace.
func (l *Local) resolveDir(dir string) (string, error) {
	if l.root == "" {
		return "", fmt.Errorf("no workspace configured: %w", ErrDenied)
	}
	if dir == "" {
		return l.root, nil
	}
	if filepath.IsAbs(dir) {
		clean := filepath.Clean(dir)
		if withinWorkspace(l.root, clean) {
			return clean, nil
		}
		if l.policy.AllowHostFS {
			return clean, nil
		}
		return "", fmt.Errorf("working directory %q outside workspace: %w", dir, ErrDenied)
	}
	resolved, err := ResolvePath(l.root, dir)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

// buildEnv returns the allow-listed environment plus a sane PATH.
func (l *Local) buildEnv(reqEnv map[string]string) []string {
	host := make(map[string]string)
	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		host[name] = value
	}
	// Request overrides only apply to allow-listed names.
	for name, value := range reqEnv {
		if l.env[name] {
			host[name] = value
		}
	}
	out := make([]string, 0, len(l.env)+1)
	for name := range l.env {
		if value, ok := host[name]; ok && name != "PATH" {
			out = append(out, name+"="+value)
		}
	}
	path := host["PATH"]
	if path == "" {
		path = strings.TrimPrefix(defaultPathPrefix, "PATH=")
	}
	out = append(out, "PATH="+path)
	return out
}

// cappedBuffer collects up to limit bytes and records whether it truncated.
type cappedBuffer struct {
	mu        sync.Mutex
	buf       []byte
	limit     int64
	truncated bool
}

func newCappedBuffer(limit int64) *cappedBuffer {
	return &cappedBuffer{limit: limit}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	remaining := c.limit - int64(len(c.buf))
	if remaining <= 0 {
		c.truncated = true
		return len(p), nil
	}
	if int64(len(p)) > remaining {
		c.buf = append(c.buf, p[:remaining]...)
		c.truncated = true
		return len(p), nil
	}
	c.buf = append(c.buf, p...)
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.buf)
}
