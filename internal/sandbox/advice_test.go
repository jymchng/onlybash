package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Each machine without a sandbox gets the one sentence that helps there.
func TestAdvice(t *testing.T) {
	for _, c := range []struct {
		name, goos string
		files      map[string]string
		err        error
		want       string
	}{
		{"macOS", "darwin", nil, ErrUnavailable, "Linux only"},
		{"Windows", "windows", nil, ErrUnavailable, "WSL 2"},
		{"WSL 1", "linux", map[string]string{"proc/version": "Linux version 4.4.0-19041-Microsoft"}, syscall.EINVAL, "--set-version"},
		{"WSL 2", "linux", map[string]string{"proc/version": "Linux version 5.15.90.1-microsoft-standard-WSL2"}, syscall.EPERM, "has to let programs"},
		{"old kernel", "linux", nil, syscall.ENOSYS, "newer Linux kernel"},
		{"limit 0", "linux", map[string]string{"proc/sys/user/max_user_namespaces": "0\n"}, syscall.ENOSPC, "max_user_namespaces="},
		{"old Debian", "linux", map[string]string{"proc/sys/kernel/unprivileged_userns_clone": "0\n"}, syscall.EPERM, "unprivileged_userns_clone=1"},
		{"Ubuntu", "linux", map[string]string{"proc/sys/kernel/apparmor_restrict_unprivileged_userns": "1\n", "proc/sys/user/max_user_namespaces": "31839\n"}, syscall.EACCES, "AppArmor"},
		{"container on Ubuntu", "linux", map[string]string{".dockerenv": "", "proc/sys/kernel/apparmor_restrict_unprivileged_userns": "1\n"}, syscall.EPERM, "container"},
	} {
		root := t.TempDir()
		for name, text := range c.files {
			p := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := advice(c.goos, root, c.err); !strings.Contains(got, c.want) || strings.Contains(got, ". ") {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

// The errno that the helper reported is there for the advice.
func TestReasonHasAdvice(t *testing.T) {
	err := unavailable(&Plan{}, missing{failedWith{errors.New("mounts: function not implemented"), syscall.ENOSYS}})
	if !errors.Is(err, ErrMissing) || !errors.Is(err, syscall.ENOSYS) {
		t.Fatal(err)
	}
	reason := Reason(err)
	if !strings.HasPrefix(reason, "mounts: function not implemented. ") || strings.Contains(reason, "nothing was run") || !strings.Contains(err.Error(), adviceHere(syscall.ENOSYS)) {
		t.Errorf("%q\n%q", reason, err)
	}
}
