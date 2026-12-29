//go:build linux && (amd64 || arm64)

package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

const supported = true

// Descriptors the helper inherits.
const (
	policyFD = 3 // the helper reads its orders here
	statusFD = 4 // and reports here; closed when the command starts
	proxyFD  = 5 // and hands over the proxy's listening socket here (Plan.Proxy)
)

// orders are what the helper is told to do.
type orders struct {
	Plan *Plan    `json:"plan"`
	Path string   `json:"path"` // the program to become
	Argv []string `json:"argv"`
	Dir  string   `json:"dir"`
}

// statusReady is written just before the command replaces the helper.
const statusReady = "ok\n"

// failure is the helper's report of a step that failed.
type failure struct {
	Stage string `json:"stage"`
	Err   string `json:"error"`
	Errno int    `json:"errno,omitempty"`
}

// guard follows one confined command's start.
type guard struct {
	plan   *Plan
	helper string     // the program that is started
	status *os.File   // our end of the status pipe
	child  []*os.File // the helper's ends
	socket *os.File   // our end of proxyFD
	proxy  *proxy     // nil unless plan.Proxy
}

// attach turns cmd into the helper, which confines itself to plan and then
// becomes the command cmd was.
func attach(cmd *exec.Cmd, helper []string, plan *Plan, hosts Hosts) (*guard, error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	data, err := json.Marshal(orders{Plan: plan, Path: cmd.Path, Argv: cmd.Args, Dir: cmd.Dir})
	if err != nil {
		return nil, errs.Errorf("sandbox: %w", err)
	}
	policyR, policyW, err := os.Pipe()
	if err != nil {
		return nil, errs.Errorf("sandbox: %w", err)
	}
	statusR, statusW, err := os.Pipe()
	if err != nil {
		_, _ = policyR.Close(), policyW.Close()
		return nil, errs.Errorf("sandbox: %w", err)
	}
	g := &guard{plan: plan, helper: helper[0], status: statusR, child: []*os.File{policyR, statusW}}
	if plan.Proxy {
		pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			g.close()
			_ = policyW.Close()
			return nil, errs.Errorf("sandbox: %w", err)
		}
		g.socket, g.proxy = os.NewFile(uintptr(pair[0]), "proxy"), newProxy(hosts)
		g.child = append(g.child, os.NewFile(uintptr(pair[1]), "proxy"))
	}
	cmd.Path, cmd.Args = helper[0], append([]string{}, helper...)
	cmd.ExtraFiles = g.child
	if plan.Backend != BackendLandlock {
		attr := cmd.SysProcAttr
		if attr == nil {
			attr = &syscall.SysProcAttr{}
			cmd.SysProcAttr = attr
		}
		attr.Cloneflags |= unix.CLONE_NEWUSER | unix.CLONE_NEWNS | unix.CLONE_NEWIPC
		if !plan.Network {
			attr.Cloneflags |= unix.CLONE_NEWNET
		}
		attr.UidMappings = []syscall.SysProcIDMap{{ContainerID: os.Geteuid(), HostID: os.Geteuid(), Size: 1}}
		attr.GidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getegid(), HostID: os.Getegid(), Size: 1}}
		// Ambient, or the exec of the helper would lose them. It gives them
		// up before the command starts.
		attr.AmbientCaps = []uintptr{unix.CAP_SYS_ADMIN, unix.CAP_SETPCAP}
		if plan.Proxy {
			attr.AmbientCaps = append(attr.AmbientCaps, unix.CAP_NET_ADMIN) // in its own network
		}
	}
	go func() { // a long command can exceed the pipe's buffer
		_, _ = policyW.Write(data)
		_ = policyW.Close()
	}()
	return g, nil
}

func (g *guard) closeChild() {
	for _, f := range g.child {
		_ = f.Close()
	}
	g.child = nil
}

func (g *guard) close() {
	g.closeChild()
	_ = g.status.Close()
	if g.socket != nil {
		_ = g.socket.Close()
	}
	if g.proxy != nil {
		g.proxy.close()
	}
}

// startProxy takes the socket that the helper listens on and serves it.
func (g *guard) startProxy() error {
	buf, oob := make([]byte, 1), make([]byte, unix.CmsgSpace(4))
	_, n, _, _, err := unix.Recvmsg(int(g.socket.Fd()), buf, oob, unix.MSG_CMSG_CLOEXEC)
	if err != nil {
		return err
	}
	msgs, err := unix.ParseSocketControlMessage(oob[:n])
	if err != nil || len(msgs) != 1 {
		return errs.Errorf("no socket for the proxy (%v)", err)
	}
	fds, err := unix.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) != 1 {
		return errs.Errorf("no socket for the proxy (%v)", err)
	}
	f := os.NewFile(uintptr(fds[0]), "proxy")
	defer func() { _ = f.Close() }()
	ln, err := net.FileListener(f)
	if err != nil {
		return err
	}
	go g.proxy.serve(ln)
	return nil
}

// startFailed explains why the helper could not even start.
func (g *guard) startFailed(err error) error {
	switch {
	case errors.Is(err, unix.ENOSPC) && !noNamespaces():
		err = errs.Errorf("too many user namespaces are in use (%w)", err)
	case errors.Is(err, unix.EACCES) && unix.Access(g.helper, unix.X_OK) != nil:
		err = errs.Errorf("OnlyBash's own program cannot be run (%w)", err)
	case errors.Is(err, unix.ENOSPC), denied(err):
		err = missing{errs.Errorf("this system does not allow unprivileged user namespaces (%w)", err)}
	}
	return unavailable(g.plan, err)
}

// denied reports an error that says that the system does not allow something
// or does not have it, and not that it cannot be done now.
func denied(err error) bool {
	return slices.ContainsFunc([]error{unix.EPERM, unix.EACCES, unix.EINVAL, unix.ENOSYS, unix.EOPNOTSUPP, unix.ENODEV}, func(no error) bool { return errors.Is(err, no) })
}

// noNamespaces reports that a limit of the namespaces is 0. With another one
// they are only used up.
func noNamespaces() bool {
	for _, kind := range []string{"user", "mnt", "ipc", "net"} {
		if data, err := os.ReadFile("/proc/sys/user/max_" + kind + "_namespaces"); err == nil && strings.TrimSpace(string(data)) == "0" {
			return true
		}
	}
	return false
}

// tryLeast starts a program under the smallest plan of the kind of p, which
// names no path of the person. The error is missing when the system does not
// let even that one start: the plan's own paths can be denied for other
// reasons.
func tryLeast(ctx context.Context, helper []string, p *Plan) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	least := &Plan{Backend: p.Backend, Network: p.Network, Proxy: p.Proxy, Least: true}
	if p.Backend != BackendLandlock {
		least.Rules = []Rule{{Path: "/etc", Access: AccessHidden}}
	}
	cmd := exec.CommandContext(ctx, helper[0], append(append([]string{}, helper[1:]...), probeArg, "{}")...)
	cmd.Dir, cmd.Env = "/", []string{defaultPathPrefix}
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killProcessGroup(cmd.Process.Pid) }
	cmd.WaitDelay = 2 * time.Second
	g, err := attach(cmd, helper, least, func(string, uint16) (bool, error) { return false, errors.New("only a probe") })
	if err != nil {
		return err
	}
	defer g.close()
	if err := cmd.Start(); err != nil {
		return g.startFailed(err)
	}
	err = g.started()
	if err != nil {
		_ = killProcessGroup(cmd.Process.Pid)
	}
	_ = cmd.Wait()
	return err
}

// started waits until the command has replaced the helper. An error means
// that it never ran.
func (g *guard) started() error {
	g.closeChild()
	data, err := io.ReadAll(io.LimitReader(g.status, 64*1024))
	if err != nil {
		return unavailable(g.plan, errs.Errorf("read the helper's status: %w", err))
	}
	rest, ready := strings.CutPrefix(string(data), statusReady)
	if ready && rest == "" {
		if g.proxy != nil {
			if err := g.startProxy(); err != nil {
				return unavailable(g.plan, errs.Errorf("the proxy: %w", err))
			}
		}
		return nil
	}
	var f failure
	if json.Unmarshal([]byte(rest), &f) != nil {
		return unavailable(g.plan, errors.New("the helper ended before the sandbox was set up"))
	}
	if ready {
		return errs.Errorf("start the command in the sandbox: %s: %w", f.Err, ErrUnavailable)
	}
	cause := errs.Errorf("%s: %s", f.Stage, f.Err)
	if denied(unix.Errno(f.Errno)) {
		if f.Stage == stageMounts && (f.Errno == int(unix.EPERM) || f.Errno == int(unix.EACCES)) {
			cause = errs.Errorf("this system does not allow unprivileged user namespaces to mount (%s: %s)", f.Stage, f.Err)
		}
		cause = missing{failedWith{cause, unix.Errno(f.Errno)}}
	}
	return unavailable(g.plan, cause)
}

// probeSpec is what the probe tries. Every attempt must fail.
type probeSpec struct {
	Create []string `json:"create"`          // folders to create a file in
	Open   []string `json:"open"`            // files to open for writing
	Read   []string `json:"read"`            // hidden files and folders
	Shown  []string `json:"shown,omitempty"` // what may be seen in them
	NoNet  bool     `json:"no_net"`
	Socket string   `json:"socket,omitempty"` // a listening Unix socket
	Server string   `json:"server,omitempty"` // a server on this computer
}

// probeDone ends the probe's output; without it the probe did not finish.
const probeDone = "probe finished"

// probePlan runs the helper with the real plan and has it try to break out.
func probePlan(ctx context.Context, helper []string, p *Plan) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	spec := probeSpec{NoNet: !p.Network && !p.Proxy}
	if p.Proxy {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return errs.Errorf("listen for the probe: %w", err)
		}
		defer func() { _ = ln.Close() }()
		spec.Server = ln.Addr().String()
	}

	if p.probeDir == "" {
		return errors.New("no folder to try a forbidden write in")
	}
	outside, err := os.MkdirTemp(p.probeDir, ".sandbox-probe-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(outside) }()
	existing := filepath.Join(outside, "existing")
	if err := os.WriteFile(existing, []byte("x"), 0o600); err != nil {
		return err
	}
	if p.Access(outside) != AccessRead {
		return errs.Errorf("%s is not read-only under this policy, so a forbidden write cannot be tried", p.probeDir)
	}
	spec.Create, spec.Open = []string{outside}, []string{existing}
	if p.Backend != BackendLandlock {
		for _, r := range p.Rules {
			fi, err := os.Stat(r.Path)
			switch {
			case p.removed(r.Path, err):
			case err != nil:
				return err
			case r.Access == AccessHidden:
				spec.Read = append(spec.Read, r.Path)
				spec.Shown = append(spec.Shown, p.shownIn(r.Path)...)
				for _, l := range p.linksIn(r.Path) {
					spec.Shown = append(spec.Shown, l.Path)
				}
			case r.Access == AccessRead && fi.IsDir():
				spec.Create = append(spec.Create, r.Path)
			case r.Access == AccessRead:
				spec.Open = append(spec.Open, r.Path)
			}
		}
	}
	// A listener the user could reach. A short path: they are limited.
	sockDir, err := os.MkdirTemp("", "ob-probe-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(sockDir) }()
	if real, _, _, err := realPath(sockDir); err != nil {
		return err
	} else if !p.Network || !within(p.Workspace, real) {
		spec.Socket = filepath.Join(real, "s")
		ln, err := net.Listen("unix", spec.Socket)
		if err != nil {
			return errs.Errorf("listen for the probe: %w", err)
		}
		defer func() { _ = ln.Close() }()
	}

	data, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	// The probe is this program again, started by the helper as any command.
	argv := append(append([]string{}, helper[1:]...), probeArg, string(data))
	cmd := exec.CommandContext(ctx, helper[0], argv...)
	cmd.Dir = p.Workspace
	cmd.Env = []string{defaultPathPrefix}
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killProcessGroup(cmd.Process.Pid) }
	cmd.WaitDelay = 2 * time.Second
	g, err := attach(cmd, helper, p, func(string, uint16) (bool, error) { return false, errors.New("only a probe") })
	if err != nil {
		return err
	}
	defer g.close()
	if err := cmd.Start(); err != nil {
		return g.startFailed(err)
	}
	startErr := g.started()
	if startErr != nil {
		_ = killProcessGroup(cmd.Process.Pid)
	}
	waitErr := cmd.Wait()
	if startErr != nil {
		return startErr
	}
	breaches, finished := strings.CutSuffix(strings.TrimSpace(out.String()), probeDone)
	if waitErr != nil || !finished {
		return errs.Errorf("the probe did not finish (%v): %s", waitErr, strings.TrimSpace(errOut.String()))
	}
	if breaches = strings.TrimSpace(breaches); breaches != "" {
		return errs.Errorf("the probe got out: %s", strings.ReplaceAll(breaches, "\n", "; "))
	}
	// Its word is not enough: look for what it should not have written.
	if left, err := os.ReadDir(outside); err != nil || len(left) != 1 {
		return errors.New("the probe wrote outside the allowed folders")
	}
	return nil
}

// noLinks opens a path in which no component may be a symbolic link.
func noLinks(dir int, path string, flags int, mode uint32) (int, error) {
	for {
		fd, err := unix.Openat2(dir, path, &unix.OpenHow{
			Flags: uint64(flags | unix.O_CLOEXEC), Mode: uint64(mode), Resolve: unix.RESOLVE_NO_SYMLINKS,
		})
		if err != unix.EINTR && err != unix.EAGAIN {
			if err != nil {
				return -1, &os.PathError{Op: "open", Path: path, Err: err}
			}
			return fd, nil
		}
	}
}

// openRegular opens a file the policy was checked for. O_NONBLOCK keeps a
// named pipe left in its place from blocking the server.
func openRegular(real string, flags int, mode uint32) (*os.File, error) {
	fd, err := noLinks(unix.AT_FDCWD, real, flags|unix.O_NONBLOCK, mode)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), real)
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, errs.Errorf("%s is not a regular file", real)
	}
	return f, nil
}

func readNoLinks(real string) ([]byte, error) {
	f, err := openRegular(real, unix.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

func writeNoLinks(real string, data []byte) error {
	if err := mkdirNoLinks(filepath.Dir(real)); err != nil {
		return err
	}
	fd, err := noLinks(unix.AT_FDCWD, filepath.Dir(real), unix.O_PATH|unix.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	return disk.OverwriteIn(openDir{fd, filepath.Dir(real)}, filepath.Base(real), data, 0o644)
}

// openDir is a disk.Dir that stays the folder it was opened as, whatever its
// path leads to later.
type openDir struct {
	fd   int
	path string
}

func (d openDir) fail(op, name string, err error) error {
	if err == nil {
		return nil
	}
	return &os.PathError{Op: op, Path: filepath.Join(d.path, name), Err: err}
}

func (d openDir) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	// O_NONBLOCK: see openRegular.
	fd, err := noLinks(d.fd, name, flag|unix.O_NONBLOCK, uint32(perm.Perm()))
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, d.fail("open", name, err)
	}
	return os.NewFile(uintptr(fd), filepath.Join(d.path, name)), nil
}

func (d openDir) Lstat(name string) (fs.FileInfo, error) {
	fd, err := unix.Openat(d.fd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, d.fail("lstat", name, err)
	}
	f := os.NewFile(uintptr(fd), filepath.Join(d.path, name))
	defer func() { _ = f.Close() }()
	return f.Stat()
}

func (d openDir) Rename(from, to string) error {
	return d.fail("rename", to, unix.Renameat(d.fd, from, d.fd, to))
}

func (d openDir) Remove(name string) error {
	return d.fail("remove", name, unix.Unlinkat(d.fd, name, 0))
}

// mkdirNoLinks is os.MkdirAll without following symbolic links.
func mkdirNoLinks(dir string) error {
	fd, err := noLinks(unix.AT_FDCWD, dir, unix.O_PATH|unix.O_DIRECTORY, 0)
	if err == nil {
		return unix.Close(fd)
	}
	if !errors.Is(err, unix.ENOENT) || dir == "/" {
		return err
	}
	if err := mkdirNoLinks(filepath.Dir(dir)); err != nil {
		return err
	}
	parent, err := noLinks(unix.AT_FDCWD, filepath.Dir(dir), unix.O_PATH|unix.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(parent) }()
	if err := unix.Mkdirat(parent, filepath.Base(dir), 0o755); err != nil && err != unix.EEXIST {
		return &os.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	return nil
}
