package worktree

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
)

const fetchTimeout = time.Minute

// Fetch gets refspecs from origin into dir's repository. Nothing asks for a
// password or about a host, so it fails where git would ask, and after a
// minute. How origin is reached, the repository's configuration says: it is
// refused in one that the person has not trusted.
func Fetch(ctx context.Context, dir string, refspecs ...string) error {
	if !config.TrustedRepository(dir) {
		return errs.Errorf("nothing is fetched into a repository that you have not trusted: its git configuration can start programs. If you trust it, run: %s", config.TrustCommand(dir))
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	env := append(cleanEnv(), "GIT_ASKPASS=") // empty: none, SSH_ASKPASS neither
	if ssh := quietSSH(ctx, dir, env); ssh != "" {
		env = append(env, "GIT_SSH_COMMAND="+ssh)
	}
	args := append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "origin"}, refspecs...)
	_, err := run(ctx, dir, env, args...)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errs.Errorf("git fetch took longer than %s", fetchTimeout)
	}
	return err
}

// quietSSH is the person's ssh command with the option that keeps it from
// asking; "" leaves another program (GIT_SSH, plink) as it is.
func quietSSH(ctx context.Context, dir string, env []string) string {
	ssh := os.Getenv("GIT_SSH_COMMAND")
	if ssh == "" {
		ssh, _ = run(ctx, dir, env, "config", "core.sshCommand")
	}
	if ssh == "" {
		if os.Getenv("GIT_SSH") != "" {
			return ""
		}
		ssh = "ssh"
	}
	program, _, _ := strings.Cut(ssh, " ")
	if name := path.Base(filepath.ToSlash(strings.Trim(program, `"'`))); name != "ssh" && name != "ssh.exe" {
		return ""
	}
	return ssh + " -oBatchMode=yes"
}
