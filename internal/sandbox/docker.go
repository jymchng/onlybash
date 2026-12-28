package sandbox

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/shell"
)

// DefaultDockerImage is used when the policy does not name an image.
const DefaultDockerImage = "alpine:3.20"

// Docker runs commands in a container. The workspace is bind-mounted at
// /workspace and the container is removed after each command.
type Docker struct {
	policy Policy
	root   string
	image  string
	bin    string

	mu     sync.Mutex
	closed bool
	procs  map[int]*exec.Cmd
}

// Compile-time assertion that Docker satisfies Executor.
var _ Executor = (*Docker)(nil)

// NewDocker returns a Docker executor. It fails when the docker CLI cannot be
// found or the policy carries no workspace.
func NewDocker(p Policy) (*Docker, error) {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return nil, errs.Errorf("docker executor unavailable: %w", err)
	}
	if strings.TrimSpace(p.Workspace) == "" {
		return nil, errs.Errorf("docker executor: workspace is required")
	}
	root, err := filepath.Abs(p.Workspace)
	if err != nil {
		return nil, errs.Errorf("docker executor: workspace: %w", err)
	}
	image := p.Config.Image
	if strings.TrimSpace(image) == "" {
		image = DefaultDockerImage
	}
	return &Docker{policy: p, root: filepath.Clean(root), image: image, bin: bin, procs: make(map[int]*exec.Cmd)}, nil
}

// Name identifies the backend.
func (d *Docker) Name() string { return "docker" }

// Exec runs req.Command inside a fresh container. The container shares the
// workspace only; network, CPU, memory and PID limits come from the policy.
func (d *Docker) Exec(ctx context.Context, req ExecRequest) (*ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, errs.Errorf("docker executor closed: %w", ErrDenied)
	}
	d.mu.Unlock()

	if strings.TrimSpace(req.Command) == "" {
		return nil, errs.Errorf("empty command: %w", ErrDenied)
	}
	workdir := "/workspace"
	if req.Dir != "" {
		if filepath.IsAbs(req.Dir) {
			if !withinWorkspace(d.root, filepath.Clean(req.Dir)) {
				return nil, errs.Errorf("working directory %q outside workspace: %w", req.Dir, ErrDenied)
			}
			rel, err := filepath.Rel(d.root, req.Dir)
			if err != nil {
				return nil, errs.Errorf("working directory: %w", err)
			}
			workdir = "/workspace/" + filepath.ToSlash(rel)
		} else {
			clean := filepath.Clean(req.Dir)
			if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
				return nil, errs.Errorf("working directory %q escapes workspace: %w", req.Dir, ErrDenied)
			}
			workdir = "/workspace/" + filepath.ToSlash(clean)
		}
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

	args := d.runArgs(workdir, req)
	cmd := exec.CommandContext(runCtx, d.bin, args...)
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
		return killProcessGroup(cmd.Process.Pid)
	}
	cmd.WaitDelay = 2 * time.Second

	started := time.Now()
	if req.Background {
		if err := cmd.Start(); err != nil {
			return nil, errs.Errorf("start background container: %w", err)
		}
		pid := cmd.Process.Pid
		d.track(pid, cmd)
		return &ExecResult{PID: pid, Duration: max(0, time.Since(started))}, nil
	}

	err := cmd.Run()
	duration := max(0, time.Since(started)) // a virtual machine's clock can step back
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
			if msg, down := dockerDaemonUnreachable(result.ExitCode, result.Stdout, result.Stderr); down {
				// The container never ran: report the daemon, not a
				// command that "exited 1".
				return result, errs.Errorf("docker executor: %s: %w", msg, ErrUnavailable)
			}
			return result, nil
		}
		return result, errs.Errorf("run container: %w", err)
	}
	result.ExitCode = 0
	return result, nil
}

// runArgs assembles the docker CLI invocation.
func (d *Docker) runArgs(workdir string, req ExecRequest) []string {
	args := []string{"run", "--rm", "-i", "-v", d.root + ":/workspace", "-w", workdir}
	if !d.policy.Network {
		args = append(args, "--network", "none")
	}
	if d.policy.CPULimit != "" {
		args = append(args, "--cpus", d.policy.CPULimit)
	}
	if d.policy.MemoryLimit != "" {
		args = append(args, "--memory", d.policy.MemoryLimit)
	}
	pids := d.policy.PidsLimit
	if pids <= 0 {
		pids = 256
	}
	args = append(args, "--pids-limit", strconv.Itoa(pids))
	for name, value := range req.Env {
		if d.envAllowed(name) {
			args = append(args, "-e", name+"="+value)
		}
	}
	for name, value := range d.policy.Env {
		args = append(args, "-e", name+"="+value)
	}
	args = append(append(args, d.image, "/bin/sh"), shell.Args("/bin/sh", req.Prelude+req.Command)...)
	return args
}

func (d *Docker) envAllowed(name string) bool {
	if len(d.policy.AllowedEnv) == 0 {
		return false
	}
	for _, allowed := range d.policy.AllowedEnv {
		if allowed == name {
			return true
		}
	}
	return false
}

// WriteFile writes a file beneath the workspace. The workspace is mounted into
// containers, so a host write is visible inside.
func (d *Docker) WriteFile(ctx context.Context, relPath string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := ResolvePath(d.root, relPath)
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
func (d *Docker) ReadFile(ctx context.Context, relPath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := ResolvePath(d.root, relPath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, errs.Errorf("read file: %w", err)
	}
	return data, nil
}

// Close kills tracked background containers.
func (d *Docker) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	for pid := range d.procs {
		_ = killProcessGroup(pid)
	}
	d.procs = nil
	return nil
}

func (d *Docker) track(pid int, cmd *exec.Cmd) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.procs[pid] = cmd
}

// dockerDaemonUnreachable reports whether a failed `docker run` never reached
// the daemon (no socket, permission denied, daemon not running), from the
// CLI's own error line, so the failure is not mistaken for the command's.
func dockerDaemonUnreachable(code int, stdout, stderr string) (string, bool) {
	if code == 0 || strings.TrimSpace(stdout) != "" {
		return "", false
	}
	line := strings.TrimSpace(stderr)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	l := strings.ToLower(line)
	for _, hint := range []string{
		"cannot connect to the docker daemon",
		"permission denied while trying to connect to the docker",
		"error during connect",
		"is the docker daemon running",
	} {
		if strings.Contains(l, hint) {
			return line, true
		}
	}
	return "", false
}
