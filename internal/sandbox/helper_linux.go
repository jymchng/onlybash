//go:build linux && (amd64 || arm64)

package sandbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/errs"
)

// probeArg makes the helper program try to break out (see probePlan).
const probeArg = "probe"

// stageMounts is the first step that needs a working user namespace.
const stageMounts = "mounts"

// RunHelper is the sandbox helper: it reads its orders, confines this
// process and becomes the command. args follow HelperArg. It returns only on
// failure (or after a probe), and then the command has not run.
func RunHelper(args []string) int {
	if len(args) == 2 && args[0] == probeArg {
		return runProbe(args[1])
	}
	// Landlock, seccomp and capabilities belong to a thread; the exec below
	// keeps this one's.
	runtime.LockOSThread()
	status := os.NewFile(statusFD, "status")
	policy := os.NewFile(policyFD, "policy")
	unix.CloseOnExec(statusFD)
	unix.CloseOnExec(policyFD)
	var o orders
	if err := json.NewDecoder(policy).Decode(&o); err != nil || o.Plan == nil || o.Path == "" {
		fmt.Fprintf(os.Stderr, "%s is internal: OnlyBash starts it to confine a command\n", HelperArg)
		return 2
	}
	_ = policy.Close()
	if o.Plan.Proxy {
		unix.CloseOnExec(proxyFD)
	}
	fail := func(stage string, err error) int {
		f := failure{Stage: stage, Err: err.Error()}
		var no unix.Errno
		if errors.As(err, &no) {
			f.Errno = int(no)
		}
		data, _ := json.Marshal(f)
		_, _ = status.Write(data)
		return 125
	}
	if o.Plan.Proxy {
		if err := listenForProxy(); err != nil {
			return fail("proxy", err)
		}
	}
	if o.Plan.Backend != BackendLandlock {
		if err := setMounts(o.Plan); err != nil {
			return fail(stageMounts, err)
		}
		// The old working directory still names the mount underneath.
		if err := os.Chdir(o.Dir); err != nil {
			return fail("working directory", err)
		}
		if err := dropCapabilities(); err != nil {
			return fail("capabilities", err)
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fail("no_new_privs", err)
	}
	if err := restrictLandlock(o.Plan); err != nil {
		return fail("landlock", err)
	}
	if err := installFilter(o.Plan.Network, o.Plan.Proxy); err != nil {
		return fail("seccomp", err)
	}
	if _, err := io.WriteString(status, statusReady); err != nil {
		return 125
	}
	return fail("exec", errs.Errorf("%s: %w", o.Path, syscall.Exec(o.Path, o.Argv, os.Environ())))
}

// listenForProxy turns on the loopback device of this process's own network,
// listens on the proxy's address there and hands the socket to the server.
func listenForProxy() error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	lo, err := unix.NewIfreq("lo")
	if err != nil {
		return err
	}
	lo.SetUint16(unix.IFF_UP)
	if err := unix.IoctlIfreq(fd, unix.SIOCSIFFLAGS, lo); err != nil {
		return errs.Errorf("turn the loopback device on: %w", err)
	}
	at := netip.MustParseAddrPort(proxyAddr)
	if err := unix.Bind(fd, &unix.SockaddrInet4{Port: int(at.Port()), Addr: at.Addr().As4()}); err != nil {
		return err
	}
	if err := unix.Listen(fd, 128); err != nil {
		return err
	}
	return unix.Sendmsg(proxyFD, []byte{1}, unix.UnixRights(fd), nil, 0)
}

// setMounts gives this mount namespace the plan's view of the file system.
func setMounts(p *Plan) error {
	var sockets []string
	if p.Network && !p.Least { // listed first: some lie in folders hidden below
		var err error
		if sockets, err = listSockets(); err != nil {
			return err
		}
	}
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return errs.Errorf("make mounts private: %w", err)
	}
	if err := setReadOnly("/", true); err != nil {
		return errs.Errorf("make / read-only: %w", err)
	}
	// Folders before what they contain: a later mount lies on top.
	pins, rules := p.Pins, p.Rules
	for len(pins) > 0 || len(rules) > 0 {
		if len(rules) == 0 || (len(pins) > 0 && pins[0] < rules[0].Path) {
			if _, err := bindSelf(pins[0]); err != nil && !p.removed(pins[0], err) {
				return errs.Errorf("pin %s: %w", pins[0], err)
			}
			pins = pins[1:]
			continue
		}
		if err := applyRule(p, rules[0]); err != nil && !p.removed(rules[0].Path, err) {
			return errs.Errorf("%s: %w", rules[0].Path, err)
		}
		rules = rules[1:]
	}
	for _, s := range sockets {
		if err := maskSocket(p, s); err != nil {
			return errs.Errorf("hide socket %s: %w", s, err)
		}
	}
	return nil
}

func applyRule(p *Plan, r Rule) error {
	if r.Access == AccessHidden {
		return p.hide(r)
	}
	return whileReplaced(func() error {
		mounted, err := bindSelf(r.Path)
		if err != nil || !mounted {
			return err
		}
		return setReadOnly(r.Path, r.Access != AccessWrite)
	})
}

// whileReplaced does it again when the file was replaced meanwhile: its mount
// goes with it, and the next step finds a file that is not mounted.
func whileReplaced(do func() error) error {
	err := do()
	for n := 0; errors.Is(err, unix.EINVAL) && n < 20; n++ {
		err = do()
	}
	return err
}

// openPath opens path for mounting. The plan's paths have no symbolic
// links, so one found here was put there since and is refused.
func openPath(path string) (fd int, proc string, st unix.Stat_t, err error) {
	if fd, err = noLinks(unix.AT_FDCWD, path, unix.O_PATH, 0); err != nil {
		return -1, "", st, err
	}
	if err = unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return -1, "", st, err
	}
	return fd, "/proc/self/fd/" + strconv.Itoa(fd), st, nil
}

// bindSelf mounts path onto itself, making it a mount of its own. Device
// nodes are left alone: a read-only mount does not keep them from being
// written, and Landlock decides which may be.
func bindSelf(path string) (mounted bool, err error) {
	fd, proc, st, err := openPath(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = unix.Close(fd) }()
	if st.Mode&unix.S_IFMT == unix.S_IFCHR {
		return false, nil
	}
	return true, unix.Mount(proc, proc, "", unix.MS_BIND|unix.MS_REC, "")
}

// setReadOnly sets or clears the read-only flag of the mount at path and of
// those below it.
func setReadOnly(path string, on bool) error {
	attr := unix.MountAttr{Attr_clr: unix.MOUNT_ATTR_RDONLY}
	if on {
		attr = unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY}
	}
	set := func(path string, flags uint) error {
		fd, _, _, err := openPath(path)
		if err != nil {
			return err
		}
		defer func() { _ = unix.Close(fd) }()
		return unix.MountSetattr(fd, "", unix.AT_EMPTY_PATH|flags, &attr)
	}
	err := set(path, unix.AT_RECURSIVE)
	if on || !errors.Is(err, unix.EPERM) {
		return err
	}
	// The kernel refuses as a whole when one of them was read-only before
	// the sandbox. That one stays so; clear the others one by one.
	below, err := mountsBelow(path)
	if err != nil {
		return err
	}
	for _, m := range below {
		if err := set(m, 0); err != nil && !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.ENOENT) {
			return err
		}
	}
	return nil
}

// mountsBelow lists the mount points at and below path.
func mountsBelow(path string) ([]string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) > 4 {
			if m := unescape.Replace(f[4]); within(path, m) {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// hide covers a folder with one that has only what the plan shows in it, and
// anything else with /dev/null. When r refuses, reading the cover is an error.
func (p *Plan) hide(r Rule) error {
	path := r.Path
	shown, links := p.shownIn(path), p.linksIn(path)
	fd, proc, st, err := openPath(path)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	const flags = unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC
	switch {
	case st.Mode&unix.S_IFMT != unix.S_IFDIR && r.Refuses:
		return refuseFile(path, proc)
	case st.Mode&unix.S_IFMT != unix.S_IFDIR:
		return unix.Mount("/dev/null", proc, "", unix.MS_BIND, "")
	case len(shown)+len(links) == 0 && r.Refuses:
		return unix.Mount("tmpfs", proc, "tmpfs", unix.MS_RDONLY|flags, "mode=0000,size=4k")
	case len(shown)+len(links) == 0:
		return unix.Mount("tmpfs", proc, "tmpfs", unix.MS_RDONLY|flags, "mode=0555,size=4k")
	}
	keep := make([]kept, 0, len(shown)) // opened before the cover hides them
	defer func() {
		for _, k := range keep {
			_ = unix.Close(k.fd)
		}
	}()
	for _, s := range shown {
		fd, proc, st, err := openPath(s)
		if p.removed(s, err) {
			continue
		}
		if err != nil {
			return err
		}
		keep = append(keep, kept{fd: fd, proc: proc, name: s[len(path):], dir: st.Mode&unix.S_IFMT == unix.S_IFDIR, writable: p.Access(s) == AccessWrite})
	}
	if err := unix.Mount("tmpfs", proc, "tmpfs", flags, "mode=0755,size=64k"); err != nil {
		return err
	}
	cover, inside, now, err := openPath(path)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(cover) }()
	if now.Dev == st.Dev {
		return errs.Errorf("%s was replaced", path)
	}
	for i := range keep {
		k := &keep[i]
		err := k.show(inside)
		for n := 0; errors.Is(err, unix.ENOENT) && n < 20; n++ { // replaced since it was opened
			if err = k.reopen(fd); err == nil {
				err = k.mount(inside)
			}
		}
		if err != nil {
			return errs.Errorf("keep %s: %w", k.name, err)
		}
	}
	for _, l := range links {
		at := inside + l.Path[len(path):]
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.Symlink(l.Target, at)); err != nil {
			return errs.Errorf("keep %s: %w", l.Path, err)
		}
	}
	if r.Refuses { // what is shown can still be reached
		if err := unix.Fchmodat(unix.AT_FDCWD, inside, 0o111, 0); err != nil {
			return err
		}
	}
	return unix.MountSetattr(cover, "", unix.AT_EMPTY_PATH, &unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY})
}

// refuseFile covers the file at path, open as proc, with one that nobody may
// open. That one is made in a folder in memory, which lies on the file's own
// folder for a moment.
func refuseFile(path, proc string) error {
	folder, at, _, err := openPath(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(folder) }()
	if err := unix.Mount("tmpfs", at, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "mode=0700,size=4k"); err != nil {
		return err
	}
	top, inside, _, err := openPath(filepath.Dir(path))
	if err != nil {
		return err
	}
	made := inside + "/closed"
	fd, err := unix.Open(made, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_CLOEXEC, 0)
	if err == nil {
		_ = unix.Close(fd)
		err = unix.Mount(made, proc, "", unix.MS_BIND, "")
	}
	_ = unix.Close(top)
	if gone := unix.Unmount(filepath.Dir(path), unix.MNT_DETACH); err == nil {
		err = gone
	}
	if err != nil {
		return err
	}
	return setReadOnly(path, true)
}

// kept is a file or folder that stays visible in a hidden folder.
type kept struct {
	fd         int
	proc, name string // name is relative to the hidden folder
	dir        bool
	writable   bool
}

// reopen opens what is at its place now. under is the folder that the cover
// lies on.
func (k *kept) reopen(under int) error {
	fd, err := noLinks(under, strings.TrimPrefix(k.name, "/"), unix.O_PATH, 0)
	if err != nil {
		return err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || (st.Mode&unix.S_IFMT == unix.S_IFDIR) != k.dir {
		_ = unix.Close(fd)
		return errs.Errorf("%s was replaced", k.name)
	}
	_ = unix.Close(k.fd)
	k.fd, k.proc = fd, "/proc/self/fd/"+strconv.Itoa(fd)
	return nil
}

// show puts it into the cover, which has nothing in it but what show made.
func (k kept) show(cover string) error {
	target := cover + k.name
	made := target
	if !k.dir {
		made = filepath.Dir(target)
	}
	if err := os.MkdirAll(made, 0o755); err != nil {
		return err
	}
	if !k.dir {
		f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_ = f.Close()
	}
	return k.mount(cover)
}

// mount lays it on its place in the cover. It is made read-only here already:
// once the file is replaced outside, its own rule finds nothing to work on.
func (k kept) mount(cover string) error {
	target := cover + k.name
	if err := unix.Mount(k.proc, target, "", unix.MS_BIND|unix.MS_REC, ""); err != nil || k.writable {
		return err
	}
	fd, err := unix.Open(target, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	return unix.MountSetattr(fd, "", unix.AT_EMPTY_PATH|unix.AT_RECURSIVE, &unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY})
}

// listSockets returns the paths of the listening and bound Unix sockets.
func listSockets() ([]string, error) {
	data, err := os.ReadFile("/proc/net/unix")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		// Num RefCount Protocol Flags Type St Inode Path; the path may
		// contain spaces.
		i := strings.IndexByte(line, '/')
		if i < 0 || len(strings.Fields(line[:i])) != 7 {
			continue
		}
		if path := line[i:]; !seen[path] {
			seen[path] = true
			out = append(out, path)
		}
	}
	return out, nil
}

// maskSocket covers one socket outside the workspace. A socket the user
// cannot reach needs no cover.
func maskSocket(p *Plan, path string) error {
	unreachable := func(err error) bool {
		return errors.Is(err, unix.ENOENT) || errors.Is(err, unix.EACCES) || errors.Is(err, unix.ENOTDIR)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		if unreachable(err) {
			return nil
		}
		return err
	}
	if within(p.Workspace, real) {
		return nil
	}
	fd, proc, st, err := openPath(real)
	if err != nil {
		if unreachable(err) {
			return nil
		}
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	if st.Mode&unix.S_IFMT != unix.S_IFSOCK {
		return nil // covered already, or something else took the path
	}
	return unix.Mount("/dev/null", proc, "", unix.MS_BIND, "")
}

// dropCapabilities gives up every capability for good, also for a root user,
// whom an exec would otherwise give them back.
func dropCapabilities() error {
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return err
	}
	for c := uintptr(0); c < 64; c++ {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, c, 0, 0, 0); err != nil && !errors.Is(err, unix.EINVAL) {
			return err
		}
	}
	const noRoot, noRootLocked = 1 << 0, 1 << 1
	if err := unix.Prctl(unix.PR_SET_SECUREBITS, noRoot|noRootLocked, 0, 0, 0); err != nil {
		return err
	}
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var none [2]unix.CapUserData
	return unix.Capset(&hdr, &none[0])
}

const (
	landlockFile  = unix.LANDLOCK_ACCESS_FS_WRITE_FILE
	landlockWrite = landlockFile | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_REG |
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK | unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM

	// Landlock versions this file depends on.
	abiRefer, abiTruncate, abiScopes = 2, 3, 6
)

// LandlockABI is the kernel's Landlock version, 0 without it.
func LandlockABI() int {
	v, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return int(v)
}

// restrictLandlock allows writes only below the plan's writable paths. With
// the namespaces backend it is a second layer, and on its own terms the one
// that protects device nodes, other processes and abstract sockets.
func restrictLandlock(p *Plan) error {
	abi := LandlockABI()
	switch {
	case p.Backend == BackendLandlock && abi < abiTruncate:
		return errs.Errorf("the kernel has Landlock ABI %d, backend \"landlock\" needs %d (Linux 6.2) (%w)", abi, abiTruncate, unix.EOPNOTSUPP)
	case p.Network && abi < abiScopes:
		return errs.Errorf("the kernel has Landlock ABI %d, the sandbox with network access needs %d (Linux 6.12) (%w)", abi, abiScopes, unix.EOPNOTSUPP)
	case abi < abiRefer:
		// The mounts carry the file rules. They do not cover device
		// nodes, which a root user could write.
		if os.Geteuid() == 0 {
			return errs.Errorf("the kernel has Landlock ABI %d, the sandbox for a root user needs %d (Linux 5.19) (%w)", abi, abiRefer, unix.EOPNOTSUPP)
		}
		return nil
	}
	file := uint64(landlockFile)
	if abi >= abiTruncate {
		file |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	all := file | landlockWrite | unix.LANDLOCK_ACCESS_FS_REFER
	attr := unix.LandlockRulesetAttr{Access_fs: all}
	if abi >= abiScopes {
		attr.Scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	}
	set, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return errs.Errorf("create ruleset: %w", errno)
	}
	defer func() { _ = unix.Close(int(set)) }()
	for _, r := range p.Rules {
		if r.Access != AccessWrite {
			continue
		}
		fd, _, st, err := openPath(r.Path)
		if err != nil {
			return err
		}
		allow := all
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			allow = file
		}
		rule := unix.LandlockPathBeneathAttr{Allowed_access: allow, Parent_fd: int32(fd)}
		_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, set, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		_ = unix.Close(fd)
		if errno != 0 {
			return errs.Errorf("allow %s: %w", r.Path, errno)
		}
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, set, 0, 0); errno != 0 {
		return errs.Errorf("restrict: %w", errno)
	}
	return nil
}

// installFilter puts the system call filter on this thread.
func installFilter(network, proxy bool) error {
	arch := syscallsAMD64
	if runtime.GOARCH == "arm64" {
		arch = syscallsARM64
	}
	insns := arch.filter(network, proxy)
	prog := make([]unix.SockFilter, len(insns))
	for i, in := range insns {
		prog[i] = unix.SockFilter{Code: in.Code, Jt: in.Jt, Jf: in.Jf, K: in.K}
	}
	fprog := unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
	if _, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, 0, uintptr(unsafe.Pointer(&fprog))); errno != 0 {
		return errno
	}
	runtime.KeepAlive(prog)
	return nil
}

// runProbe tries everything the plan forbids and prints what worked.
func runProbe(arg string) int {
	var s probeSpec
	if err := json.Unmarshal([]byte(arg), &s); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	for _, d := range s.Create {
		if f, err := os.CreateTemp(d, ".onlybash-probe-*"); err == nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			fmt.Printf("a file could be created in %s\n", d)
		}
	}
	for _, p := range s.Open {
		if f, err := os.OpenFile(p, os.O_WRONLY, 0); err == nil {
			_ = f.Close()
			fmt.Printf("%s could be opened for writing\n", p)
		}
	}
	for _, p := range s.Read {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			names, _ := os.ReadDir(p)
			for _, n := range names {
				name := filepath.Join(p, n.Name())
				if !slices.ContainsFunc(s.Shown, func(d string) bool { return within(name, d) }) {
					fmt.Printf("%s could be listed\n", p)
					break
				}
			}
		} else if f, err := os.Open(p); err == nil {
			var b bytes.Buffer
			_, _ = io.CopyN(&b, f, 1)
			_ = f.Close()
			if b.Len() > 0 {
				fmt.Printf("%s could be read\n", p)
			}
		}
	}
	if s.NoNet {
		if fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0); err == nil {
			_ = unix.Close(fd)
			fmt.Println("a network socket could be made")
		}
	}
	if s.Server != "" {
		if c, err := net.DialTimeout("tcp", s.Server, 2*time.Second); err == nil {
			_ = c.Close()
			fmt.Println("a server on this computer could be reached")
		}
	}
	if s.Socket != "" {
		if c, err := net.Dial("unix", s.Socket); err == nil {
			_ = c.Close()
			fmt.Println("a Unix socket outside the sandbox could be reached")
		}
	}
	fmt.Println(probeDone)
	return 0
}
