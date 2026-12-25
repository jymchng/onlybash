package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/tui"
)

func TestJoinWorktreeValue(t *testing.T) {
	got := strings.Join(joinWorktreeValue([]string{"-p", "-w", "mywt", "fix it", "--worktree", "--model", "m"}), "|")
	if got != "-p|-w=mywt|fix it|--worktree|--model|m" {
		t.Fatalf("got %s", got)
	}
}

func TestCreateWorktree(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.email=a@b", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	ctx := context.Background()
	made, err := createWorktree(ctx, repo, "mywt", "", true)
	if err != nil || len(made.Notes) != 1 || !strings.Contains(made.Notes[0], "no remote") {
		t.Fatalf("%+v %v", made, err)
	}
	path := made.Path
	real, _ := filepath.EvalSymlinks(repo) // as git names it
	if want := filepath.Join(real, ".onlybash", "worktrees", "mywt"); path != want {
		t.Fatalf("path %s, want %s", path, want)
	}
	if b := branchOf(ctx, path); b != "worktree-mywt" {
		t.Fatalf("branch %q", b)
	}
	// The same name again continues in the same worktree.
	if again, err := createWorktree(ctx, repo, "mywt", "", true); err != nil || again.Path != path || len(again.Notes) != 0 {
		t.Fatalf("reuse: %+v %v", again, err)
	}
	if _, err := createWorktree(ctx, repo, "../escape", "", false); err == nil {
		t.Fatal("bad name accepted")
	}
	if _, err := createWorktree(ctx, t.TempDir(), "x", "", false); err == nil || !strings.Contains(err.Error(), "git repository") {
		t.Fatalf("outside a repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		t.Fatal(err)
	}
}

// An approved WorktreeCreate hook makes the worktree of -w; one that waits
// for an approval is named and does nothing.
func TestHookedWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test hook is a shell script")
	}
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	if err := os.MkdirAll(filepath.Join(home, ".onlybash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".onlybash", "settings.json"),
		[]byte(`{"hooks":{"WorktreeCreate":[{"hooks":[{"type":"command","command":"mkdir wt && echo wt"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if path, ok, warn, err := hookedWorktree(ctx, dir, "x", hooks.Load(dir, nil), nil); ok || err != nil || !strings.Contains(warn, "approve") {
		t.Fatalf("%q %v %q %v", path, ok, warn, err)
	}
	for _, src := range hooks.Load(dir, nil).Sources {
		if len(src.Handlers) > 0 {
			if err := hooks.Decide(src, hooks.Approved); err != nil {
				t.Fatal(err)
			}
		}
	}
	if path, ok, _, err := hookedWorktree(ctx, dir, "x", hooks.Load(dir, nil), nil); !ok || err != nil || filepath.Base(path) != "wt" {
		t.Fatalf("%q %v %v", path, ok, err)
	}
}

// Quitting in a worktree: a clean one goes, work and a name are asked about,
// and anything but "2" keeps it, as does somebody else in it.
func TestQuitInAWorktree(t *testing.T) {
	for name, c := range map[string]struct {
		change, named bool
		answer, tasks string
		why           string
		asked, gone   bool
	}{
		"clean":     {gone: true},
		"named":     {named: true, answer: "\n", asked: true},
		"work":      {change: true, answer: "", asked: true},
		"work, no":  {change: true, answer: "remove\n", asked: true},
		"work, yes": {change: true, answer: "2\n", asked: true, gone: true},
		"running":   {tasks: `{"id":"tsk_1","session_id":"ses_me","state":"RUNNING"}`, why: "work still goes on"},
		"other":     {tasks: `{"id":"tsk_1","session_id":"ses_other","state":"COMPLETED","metadata":{"project_dir":"TREE"}}`, why: "another session works in it: ses_other"},
		"left":      {tasks: `{"id":"tsk_1","session_id":"ses_other","state":"COMPLETED","metadata":{"project_dir":"/elsewhere"}}`, gone: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			repo := t.TempDir()
			for _, args := range [][]string{{"init", "-q"}, {"-c", "user.email=a@b", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"}} {
				if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %s", args, out)
				}
			}
			ctx := context.Background()
			tree, err := createWorktree(ctx, repo, "try", "", false)
			if err != nil {
				t.Fatal(err)
			}
			if c.change {
				if err := os.WriteFile(filepath.Join(tree.Path, "new.txt"), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			path, _ := json.Marshal(tree.Path)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/shells") {
					_, _ = io.WriteString(w, `{"shells":[]}`)
					return
				}
				_, _ = io.WriteString(w, `{"tasks":[`+strings.ReplaceAll(c.tasks, `"TREE"`, string(path))+`]}`)
			}))
			defer srv.Close()
			t.Chdir(tree.Path)
			q := &quitTree{path: tree.Path, main: tree.Repo, base: tree.Base, branch: tree.Branch}
			var out strings.Builder
			q.leave(ctx, client.New(srv.URL), tui.Quit{SessionID: "ses_me", Named: c.named}, nil, strings.NewReader(c.answer), &out)
			_, err = os.Stat(tree.Path)
			if os.IsNotExist(err) != c.gone || strings.Contains(out.String(), "Choose 1 or 2") != c.asked || strings.Contains(out.String(), "Worktree kept at") == c.gone || !strings.Contains(out.String(), c.why) {
				t.Errorf("gone %v\n%s", os.IsNotExist(err), out.String())
			}
			t.Chdir(repo)
		})
	}
}
