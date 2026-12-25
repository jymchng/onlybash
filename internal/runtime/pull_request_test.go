package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// A conversation is linked to the pull requests its commands name, and after
// a push to the open one of its branch.
func TestLinkPullRequest(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_DISABLE_NONESSENTIAL_TRAFFIC", "")
	bin := t.TempDir()
	for name, body := range map[string]string{
		"gh":  `case "$2" in create) echo https://github.com/o/r/pull/7;; view) echo '{"url":"https://github.com/o/r/pull/8","state":"OPEN"}';; merge) echo merged;; close) echo https://github.com/o/r/pull/9; exit 1;; esac`,
		"git": `case "$1" in push) echo pushed;; *) PATH="${PATH#*:}" exec git "$@";; esac`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	repo := newReviewRepo(t)
	run := func(commands ...string) (links []string) {
		t.Helper()
		var turns []*model.Response
		for i, c := range commands {
			turns = append(turns, toolTurn(call("c"+string(rune('a'+i)), "bash", map[string]any{"command": c})))
		}
		tr := newTestRun(t, append(turns, done())...)
		ex := sandbox.NewLocal(sandbox.Policy{Workspace: repo.dir})
		defer ex.Close()
		tr.cfg.Executor, tr.cfg.Workspace, tr.cfg.StateDir = ex, repo.dir, t.TempDir()
		tr.cfg.LinkPR = func(l string) { links = append(links, l) }
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		return links
	}
	const at = "https://github.com/o/r/pull/"
	if got := run("gh pr create --fill", "gh pr merge", "gh pr close 9", "echo "+at+"5", "git push"); !slices.Equal(got, []string{at + "7"}) {
		t.Errorf("linked %q; gh is not asked where nobody trusts the folder", got)
	}
	q, err := config.AskAboutFolder(repo.dir)
	if err != nil || q == nil || q.Answer(true) != nil {
		t.Fatal(q, err)
	}
	if got := run("git push -u origin HEAD"); !slices.Equal(got, []string{at + "8"}) {
		t.Errorf("after a push: %q", got)
	}
}
