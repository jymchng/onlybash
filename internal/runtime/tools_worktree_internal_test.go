package runtime

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/pin"
)

// A run in a worktree does nothing in the main checkout, whatever the mode.
func TestApart(t *testing.T) {
	main := t.TempDir()
	top := filepath.Join(main, ".onlybash", "worktrees", "a")
	for _, d := range []string{filepath.Join(top, "sub"), filepath.Join(main, "src")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &Config{Workspace: top, Apart: &Apart{Top: top, Main: main}}
	slash := filepath.ToSlash(main)
	cmds := map[string]bool{
		"cd " + slash + " && make":                        true,
		"cd ../../.. && git status":                       true,
		"cd sub && cd ../../../.. && ls":                  true,
		"pushd '" + slash + "/src'":                       true,
		"git -C " + slash + " reset --hard":               true,
		"git -c a=b -C ../../../ log":                     true,
		"git --git-dir=" + slash + "/.git log":            true,
		"git --work-tree " + slash + " checkout .":        true,
		"GIT_DIR=" + slash + "/.git git log":              true,
		"export GIT_WORK_TREE='" + slash + "'; git reset": true,
		"cd sub && make":                                  false,
		"cd " + filepath.ToSlash(top) + " && git status":  false,
		"git -C sub log":                                  false,
		"git commit -m 'cd " + slash + "'":                false,
		"git log -- -C " + slash:                          false,
		"cd /tmp && ls":                                   false,
		"cat " + slash + "/go.mod":                        false,
		"git.exe -C " + slash + " log":                    true,
	}
	if runtime.GOOS == "windows" { // the other ways to write the same folder
		for _, p := range []string{strings.ToUpper(slash), strings.ToLower(slash), "'" + main + "'", "'" + strings.ToUpper(main) + "'", "/" + slash[:1] + slash[2:], filepath.ToSlash(pin.Resolved(main))} {
			for _, c := range []string{"cd ", "git -C ", "git --git-dir ", "git --work-tree=", "GIT_DIR="} {
				cmds[c+p+" log"] = true
			}
		}
	}
	for cmd, refused := range cmds {
		if r := cfg.apart(permExec, cmd); (r != nil) != refused {
			t.Errorf("%s: refused %v", cmd, r != nil)
		}
	}
	if cfg.apart(permEdit, filepath.Join(main, "src", "x.go")) == nil || cfg.apart(permEdit, filepath.Join(top, "x.go")) != nil {
		t.Error("files")
	}
	if r := cfg.apart(permExec, "cd "+slash); r == nil || !strings.Contains(r.Data["error"].(string), "worktree") {
		t.Errorf("%+v", r)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(main, link); err == nil { // Windows may not let us
		if cfg.apart(permEdit, filepath.Join(link, "new", "x.go")) == nil || cfg.apart(permExec, "git --git-dir="+filepath.ToSlash(link)+"/none log") == nil {
			t.Error("a new file behind a link to the main checkout")
		}
	}
	if (&Config{Workspace: main}).apart(permExec, "cd "+slash) != nil {
		t.Error("outside a worktree")
	}
}
