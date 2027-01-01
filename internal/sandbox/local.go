package sandbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/shell"
)

// Defaults applied by the local executor when the request does not specify a
// value or the policy leaves them empty.
const (
	defaultTimeout    = 30 * time.Second
	defaultMaxOutput  = 64 * 1024
	defaultAllowEnv   = "PATH"
	defaultPathPrefix = "PATH=/usr/local/bin:/usr/bin:/bin:/usr/local/sbin:/usr/sbin:/sbin"
)

// InCommand is set in the environment of the agent's commands, of hooks and of
// MCP servers, so that an OnlyBash started by one knows it (server.fromCommand).
const InCommand = "ONLYBASH_IN_COMMAND"

// Local runs commands as child processes on the host. It uses a process group
// so that a timeout kills grandchildren, caps captured output and confines
// the working directory to the workspace unless the policy allows host
// filesystem access.
type Local struct {
	policy Policy
	root   string
	env    map[string]bool
	box    *box // set by NewConfined only: confines every command

	mu     sync.Mutex
	closed bool
	pids   []int
}

// Compile-time assertion that Local satisfies Executor.
var _ Executor = (*Local)(nil)

// NewLocal returns a local-process executor governed by p. Its commands are
// not confined; see NewConfined.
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

// Exec runs req.Command through the shell (shell.Path) inside the workspace.
// When it could not be started for want of processes or open files, nothing was
// run, and it is tried again for a while.
func (l *Local) Exec(ctx context.Context, req ExecRequest) (*ExecResult, error) {
	for until := time.Now().Add(roomWait); ; {
		res, err := l.execOnce(ctx, req)
		if err == nil || !noRoom(err) {
			return res, err
		}
		if time.Now().After(until) {
			return nil, errs.Errorf("nothing was run: for %s there was no process or open file to be had for the command. Try again later, stop what is not needed, or raise the limits (ulimit -u, ulimit -n, the pids limit of the container or service): %w", roomWait, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500*time.Millisecond + rand.N(time.Second)):
		}
	}
}

func (l *Local) execOnce(ctx context.Context, req ExecRequest) (*ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, errs.Errorf("local executor closed: %w", ErrDenied)
	}
	l.mu.Unlock()

	if strings.TrimSpace(req.Command) == "" {
		return nil, errs.Errorf("empty command: %w", ErrDenied)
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

	leave, err := waitForRoom(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	path := cmp.Or(req.Shell, shell.Path())
	if why := shell.RefusesFolder(path, dir); why != "" {
		return nil, errors.New(why)
	}
	if req.Bound {
		req.Prelude = boundPrelude + req.Prelude
	}
	last := req.notAfterUs(path)
	if last {
		req.Prelude = lastPrelude + req.Prelude
	}
	cmd := shell.Command(runCtx, path, req.Prelude+req.Command)
	cmd.Dir = dir
	cmd.Env = l.buildEnv(req.Env)
	addPath(cmd.Env, req.Path)
	cmd.Stdin = strings.NewReader(req.Stdin)
	if req.Bound {
		release, err := bind(cmd, path)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	if last {
		release, err := bindLast(cmd)
		if err != nil {
			return nil, err
		}
		defer release()
	}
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

	var g *guard
	if req.ReadOnly && (l.box == nil || req.Unsandboxed) {
		return nil, errs.Errorf("a read-only command needs the sandbox: %w", ErrUnavailable)
	}
	if l.box != nil && !req.Unsandboxed {
		plan, err := l.box.plan(ctx, req.ReadOnly)
		if err != nil {
			return nil, err
		}
		if g, err = attach(cmd, l.box.prober.helper, plan, l.box.want.Hosts); err != nil {
			return nil, err
		}
		defer g.close()
		if l.policy.Replaced != nil && !req.Background {
			covered := plan.coveredFiles()
			defer func() {
				if paths := uncovered(covered); paths != nil {
					l.policy.Replaced(paths)
				}
			}()
		}
		if plan.Proxy {
			cmd.Env = append(slices.DeleteFunc(cmd.Env, isProxyVar), proxyEnv()...)
		}
	}

	started := time.Now()
	if req.Background {
		if err := cmd.Start(); err != nil {
			if g != nil {
				err = forNow(g.plan, g.startFailed(err))
			}
			return nil, errs.Errorf("start background command: %w", err)
		}
		leaveRoom(cmd.Process.Pid)
		if g != nil {
			if err := g.started(); err != nil {
				_ = killProcessGroup(cmd.Process.Pid)
				_ = cmd.Wait()
				return nil, forNow(g.plan, err)
			}
		}
		pid := cmd.Process.Pid
		l.track(pid)
		if g != nil && g.proxy != nil {
			go func(p *proxy) {
				for processGroupAlive(pid) {
					time.Sleep(5 * time.Second)
				}
				p.close()
			}(g.proxy)
			g.proxy = nil // it serves on after this call
		}
		_ = cmd.Process.Release()
		return &ExecResult{PID: pid, Duration: max(0, time.Since(started))}, nil
	}

	var confineErr error
	over, ended, err := startOwned(ctx, cmd)
	defer ended()
	if err == nil {
		leaveRoom(cmd.Process.Pid)
		if g != nil {
			// Whether the sandbox was set up is told apart from the
			// command's own exit code.
			if confineErr = forNow(g.plan, g.started()); confineErr != nil {
				_ = killProcessGroup(cmd.Process.Pid)
			}
		}
		err = cmd.Wait()
		over()
	} else if g != nil {
		confineErr = forNow(g.plan, g.startFailed(err))
	}
	duration := max(0, time.Since(started)) // a virtual machine's clock can step back
	result := &ExecResult{
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		Duration:  duration,
		Truncated: stdout.truncated || stderr.truncated,
	}
	if g != nil && g.proxy != nil {
		result.RefusedHosts = g.proxy.refusedHosts()
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		result.TimedOut = true
		result.ExitCode = -1
		return result, nil
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if confineErr != nil {
		return nil, confineErr
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) { // that one ended well; something it left behind holds its output
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		return result, errs.Errorf("run command: %w", err)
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
		return errs.Errorf("local executor closed: %w", ErrDenied)
	}
	target, err := ResolvePath(l.root, relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return errs.Errorf("write file: mkdir: %w", err)
	}
	if err := disk.Overwrite(target, data, 0o644); err != nil {
		return errs.Errorf("write file: %w", err)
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
		return nil, errs.Errorf("read file: %w", err)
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
		return "", errs.Errorf("no workspace configured: %w", ErrDenied)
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
		return "", errs.Errorf("working directory %q outside workspace: %w", dir, ErrDenied)
	}
	resolved, err := ResolvePath(l.root, dir)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

// systemEnv are the variables Windows programs need to start and to find the
// user's folders. None holds a secret.
var systemEnv = func() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	return []string{"SystemRoot", "SystemDrive", "ComSpec", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "USERNAME",
		"HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "ProgramData", "ProgramFiles", "ProgramFiles(x86)"}
}()

// envKey is name as looked up: Windows names ignore case ("Path").
func envKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// buildEnv returns the allow-listed environment plus a sane PATH, and with
// Policy.Inherit what else of the environment a command may see.
func (l *Local) buildEnv(reqEnv map[string]string) []string {
	host := make(map[string]string)
	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		host[envKey(name)] = value
	}
	// Request overrides only apply to allow-listed names.
	for name, value := range reqEnv {
		if l.env[name] {
			host[envKey(name)] = value
		}
	}
	out := make([]string, 0, len(l.env)+1)
	for name := range l.env {
		if value, ok := host[envKey(name)]; ok && name != "PATH" {
			out = append(out, name+"="+value)
		}
	}
	for _, name := range systemEnv {
		if value, ok := host[envKey(name)]; ok && !l.env[name] {
			out = append(out, name+"="+value)
		}
	}
	if l.policy.Inherit {
		got := map[string]bool{}
		for _, kv := range out {
			name, _, _ := strings.Cut(kv, "=")
			got[envKey(name)] = true
		}
		for _, kv := range inherited(os.Environ(), l.policy.SecretEnv) {
			if name, _, _ := strings.Cut(kv, "="); !got[envKey(name)] {
				out = append(out, kv)
			}
		}
		// The home folder the permission checks put in the place of ~.
		if home, err := os.UserHomeDir(); err == nil && !got["HOME"] {
			out = append(out, "HOME="+home)
		}
	}
	path := host["PATH"]
	if path == "" {
		path = strings.TrimPrefix(defaultPathPrefix, "PATH=")
	}
	out = append(out, "PATH="+path)
	if l.policy.Inherit {
		out = append(out, InCommand+"=1")
	}
	if len(l.policy.Env) > 0 {
		own := map[string]bool{}
		for name := range l.policy.Env {
			own[envKey(name)] = true
		}
		out = slices.DeleteFunc(out, func(kv string) bool { name, _, _ := strings.Cut(kv, "="); return own[envKey(name)] })
		for name, value := range l.policy.Env {
			out = append(out, name+"="+value)
		}
	}
	if hidden := l.policy.HiddenEnv; len(hidden) > 0 {
		out = slices.DeleteFunc(out, func(kv string) bool {
			name, _, _ := strings.Cut(kv, "=")
			return slices.ContainsFunc(hidden, func(h string) bool { return envKey(h) == envKey(name) })
		})
	}
	return out
}

// cappedBuffer collects a stream within limit bytes: the first half
// verbatim and the newest half in a ring, with a count of what was dropped
// between them (PRD-046). Tools print their summary and decisive errors
// last, so the end of long output must survive the cap, not only the start.
type cappedBuffer struct {
	mu        sync.Mutex
	head      []byte
	headCap   int
	tail      []byte // ring of the newest bytes once head is full
	tailCap   int
	tailStart int
	dropped   int64
	truncated bool
}

func newCappedBuffer(limit int64) *cappedBuffer {
	headCap := int(limit / 2)
	return &cappedBuffer{headCap: headCap, tailCap: int(limit) - headCap}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	if room := c.headCap - len(c.head); room > 0 {
		k := min(room, len(p))
		c.head = append(c.head, p[:k]...)
		p = p[k:]
	}
	if len(p) == 0 {
		return n, nil
	}
	if c.tailCap <= 0 {
		c.dropped += int64(len(p))
		c.truncated = true
		return n, nil
	}
	if len(p) >= c.tailCap {
		c.dropped += int64(len(c.tail) + len(p) - c.tailCap)
		c.tail = append(c.tail[:0], p[len(p)-c.tailCap:]...)
		c.tailStart = 0
		c.truncated = c.dropped > 0
		return n, nil
	}
	if room := c.tailCap - len(c.tail); room > 0 {
		k := min(room, len(p))
		c.tail = append(c.tail, p[:k]...)
		p = p[k:]
	}
	for len(p) > 0 {
		k := copy(c.tail[c.tailStart:], p)
		c.dropped += int64(k)
		c.truncated = true
		p = p[k:]
		c.tailStart = (c.tailStart + k) % c.tailCap
	}
	return n, nil
}

// String is the kept head, a note of how many bytes were dropped, and the
// kept tail.
func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	tail := c.tail
	if c.tailStart > 0 {
		tail = append(append([]byte(nil), c.tail[c.tailStart:]...), c.tail[:c.tailStart]...)
	}
	if c.dropped == 0 {
		return string(c.head) + string(tail)
	}
	return string(c.head) + fmt.Sprintf("\n... [%d bytes omitted] ...\n", c.dropped) + string(tail)
}
