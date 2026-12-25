package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func trust(t *testing.T, dir string) {
	t.Helper()
	q, err := config.AskAboutFolder(dir)
	if err != nil || q == nil {
		t.Fatal(q, err)
	}
	if err := q.Answer(true); err != nil {
		t.Fatal(err)
	}
}

func TestFetch(t *testing.T) {
	dir := repo(t)
	origin := t.TempDir()
	git(t, origin, "init", "-q", "-b", "main")
	git(t, origin, "-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "--allow-empty", "-m", "x")
	git(t, origin, "update-ref", "refs/pull/7/head", "HEAD")
	git(t, dir, "remote", "add", "origin", origin)
	ctx := context.Background()
	const spec = "+refs/pull/7/head:refs/onlybash/pr-7"
	if err := Fetch(ctx, dir, spec); err == nil || !strings.Contains(err.Error(), "onlybash trust") {
		t.Fatalf("without trust: %v", err)
	}
	trust(t, dir)
	if err := Fetch(ctx, dir, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := Git(ctx, dir, "rev-parse", "--verify", "refs/onlybash/pr-7"); err != nil {
		t.Error(err)
	}
	if err := Fetch(ctx, dir, "+refs/pull/8/head:refs/onlybash/pr-8"); err == nil {
		t.Error("a ref that is not there")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "FETCH_HEAD")); err == nil {
		t.Error("FETCH_HEAD was written")
	}
}

// ssh gets the option that keeps it from asking, also when the person named
// a command of their own.
func TestFetchNeverAsks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for ssh is a shell script")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip(err)
	}
	dir := repo(t)
	bin := t.TempDir()
	seen := filepath.Join(bin, "seen")
	write(t, filepath.Join(bin, "ssh"), "#!/bin/sh\necho \"$@ askpass=[$GIT_ASKPASS] prompt=$GIT_TERMINAL_PROMPT\" >> "+seen+"\nexit 1\n")
	git(t, dir, "remote", "add", "origin", "git@host.invalid:o/r.git")
	trust(t, dir)
	t.Setenv("GIT_SSH", "")
	for _, c := range []struct{ env, config, want string }{
		{"", "", "-oBatchMode=yes"},
		{filepath.Join(bin, "ssh") + " -i key", "", "-i key -oBatchMode=yes"},
		{"", filepath.Join(bin, "ssh") + " -p 22", "-p 22 -oBatchMode=yes"},
	} {
		_ = os.Remove(seen)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GIT_SSH_COMMAND", c.env)
		if c.config != "" {
			git(t, dir, "config", "core.sshCommand", c.config)
		}
		if err := Fetch(context.Background(), dir, "HEAD:refs/onlybash/x"); err == nil {
			t.Error("the stand-in fails, and the fetch does not")
		}
		data, _ := os.ReadFile(seen)
		if s := string(data); !strings.Contains(s, c.want) || !strings.Contains(s, "askpass=[] prompt=0") {
			t.Errorf("%+v: ssh got %q", c, s)
		}
	}
}
