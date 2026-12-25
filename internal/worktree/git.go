// Package worktree makes, checks and removes git worktrees for sessions and
// subagents.
package worktree

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
)

// Git runs git in dir and returns what it printed, without space around it. A
// repository's configuration can name programs: those of one that the person
// has not trusted do not run.
func Git(ctx context.Context, dir string, args ...string) (string, error) {
	env := cleanEnv()
	if !config.TrustedRepository(dir) {
		more, err := inert(ctx, dir, env)
		if err != nil {
			return "", err
		}
		env = append(env, more...)
	}
	return run(ctx, dir, env, args...)
}

func run(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return "", errs.Errorf("git %s: %w: %s", strings.Join(args, " "), err, text)
	}
	return text, nil
}

// cleanEnv is the environment without variables that point git at another
// repository. The person's own choice of configuration files and ssh stays.
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch up := strings.ToUpper(name); {
		case !strings.HasPrefix(up, "GIT_"), strings.HasPrefix(up, "GIT_SSL_"), strings.HasPrefix(up, "GIT_SSH"),
			up == "GIT_CONFIG_GLOBAL", up == "GIT_CONFIG_SYSTEM", up == "GIT_CONFIG_NOSYSTEM", up == "GIT_CEILING_DIRECTORIES":
			env = append(env, kv)
		}
	}
	return append(env, "GIT_TERMINAL_PROMPT=0")
}

// inert are the variables that keep a repository's own configuration from
// starting a program: hooks, a file watcher, ssh, and the filters its files
// go through. Reading the configuration starts none.
func inert(ctx context.Context, dir string, env []string) ([]string, error) {
	set := [][2]string{{"core.hooksPath", os.DevNull}, {"core.fsmonitor", "false"}, {"core.sshCommand", "false"}, {"core.askPass", ""},
		{"submodule.recurse", "false"}, {"gc.auto", "0"}, {"maintenance.auto", "false"}, {"protocol.allow", "never"}}
	out, _ := run(ctx, dir, env, "config", "-z", "--show-scope", "--name-only", "--get-regexp", `^(filter|includeif)\.`) // none: exit 1
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		scope, key := strings.TrimSpace(fields[i]), fields[i+1]
		if scope != "local" && scope != "worktree" {
			continue // the person's own
		}
		if strings.HasPrefix(strings.ToLower(key), "includeif.") {
			// What it includes depends on the branch and the folder, so
			// the worktree could have filters that are not seen here.
			return nil, errs.Errorf("the git configuration of this repository has a conditional include (includeIf), and you have not trusted the repository: see `onlybash trust`")
		}
		if at := strings.LastIndexByte(key, '.'); at > 0 {
			for _, k := range []string{"clean", "smudge", "process"} {
				set = append(set, [2]string{key[:at+1] + k, ""})
			}
			set = append(set, [2]string{key[:at+1] + "required", "false"})
		}
	}
	more := []string{"GIT_NO_LAZY_FETCH=1", "GIT_CONFIG_COUNT=" + strconv.Itoa(len(set))}
	for i, kv := range set {
		n := strconv.Itoa(i)
		more = append(more, "GIT_CONFIG_KEY_"+n+"="+kv[0], "GIT_CONFIG_VALUE_"+n+"="+kv[1])
	}
	return more, nil
}
