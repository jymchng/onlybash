package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// advice is one sentence that says what to install or set where the sandbox is
// missing because of err. root is the root of the files that tell.
func advice(goos, root string, err error) string {
	if goos != "linux" {
		return `The sandbox exists on Linux only (on Windows also inside WSL 2); here "executor": "docker" confines commands`
	}
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(root, name))
		return strings.TrimSpace(string(data))
	}
	has := func(name string) bool { _, err := os.Lstat(filepath.Join(root, name)); return err == nil }
	kernel := read("proc/version")
	switch {
	case strings.Contains(kernel, "Microsoft") && !strings.Contains(kernel, "WSL2"):
		return "WSL 1 has no sandbox: `wsl --set-version <distribution> 2` in Windows makes it WSL 2"
	case errors.Is(err, syscall.ENOSYS), errors.Is(err, syscall.EOPNOTSUPP), errors.Is(err, syscall.EINVAL):
		return "It needs a newer Linux kernel: 5.12, for root 5.19, with sandboxNetwork 6.12"
	case read("proc/sys/user/max_user_namespaces") == "0":
		return "To allow it: `sudo sysctl -w user.max_user_namespaces=10000`"
	case read("proc/sys/kernel/unprivileged_userns_clone") == "0":
		return "To allow it: `sudo sysctl -w kernel.unprivileged_userns_clone=1`"
	case has(".dockerenv"), has("run/.containerenv"):
		return "To allow it in this container, start the container with a seccomp profile that lets it make user namespaces and mount in them"
	case read("proc/sys/kernel/apparmor_restrict_unprivileged_userns") == "1":
		return "To allow it, give OnlyBash an AppArmor profile with `userns` (docs/configuration.md, Where the sandbox works)"
	}
	return "The system has to let programs without root make user namespaces and mount in them"
}

// Reason is why there is no sandbox and what to do about it, without the
// choices that err has too.
func Reason(err error) string {
	if m := (missing{}); errors.As(err, &m) {
		return m.Error() + ". " + adviceHere(m.error)
	}
	return err.Error()
}

func adviceHere(err error) string {
	if !supported {
		return advice("", "", err)
	}
	return advice(runtime.GOOS, "/", err)
}

// failedWith is an error of the helper with the errno behind it.
type failedWith struct {
	error
	errno syscall.Errno
}

func (f failedWith) Unwrap() error { return f.errno }
