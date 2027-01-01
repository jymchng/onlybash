package runtime

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestOutsideTheWorkingFolders(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	root, other, added := t.TempDir(), t.TempDir(), t.TempDir()
	for _, d := range []string{filepath.Join(root, "sub"), filepath.Join(root, ".claude")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(other, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	o, a := filepath.ToSlash(other), filepath.ToSlash(added)
	cfg := &Config{Workspace: root, ExtraDirs: []string{added}, BlockReads: true, BlockWrites: true}
	cmds := map[string]bool{
		"cat " + o + "/f":                          true,
		"cat '" + o + "'/*":                        true,
		"cat " + o + "/*":                          true,
		"wc -l < " + o + "/f":                      true,
		"sudo sh -c 'cat " + o + "/f'":             true,
		"cd sub && cat ../../x":                    true,
		"cd " + o + " && ls":                       true,
		"cd && ls":                                 true,
		"echo x > " + o + "/new":                   true,
		"cp sub/a " + o + "/a":                     true,
		"rm " + o + "/f":                           true,
		"echo x > .claude/settings.json":           true,
		"tee sub/../.onlybash/settings.local.json": true,
		"cat .claude/settings.json":                false,
		"cd sub && cat ../x && cd - && cat y":      false,
		"cat " + a + "/f > sub/f 2>/dev/null":      false,
		"grep -r x . | sort > " + a + "/out":       false,
		"make && ls " + o:                          false, // not seen, as said in the docs
	}
	if err := os.Symlink(other, filepath.Join(root, "link")); err == nil {
		cmds["cat link/f"] = true
	}
	for cmd, refused := range cmds {
		if r := cfg.outside(permExec, cmd); (r != nil) != refused {
			t.Errorf("%s: %+v", cmd, r)
		}
	}
	for path, refused := range map[string]bool{"sub/x": false, filepath.Join(other, "x"): true, filepath.Join(added, "x"): false, ".onlybash/settings.json": true} {
		if r := cfg.outside(permEdit, path); (r != nil) != refused {
			t.Errorf("edit %s: %+v", path, r)
		}
	}
	reads, writes := &Config{Workspace: root, BlockReads: true}, &Config{Workspace: root, BlockWrites: true}
	if reads.outside(permExec, "rm "+o+"/f") != nil || writes.outside(permExec, "cat "+o+"/f") != nil || writes.outside(permExec, "cd "+o+" && touch x") == nil {
		t.Error("one key does the other's work")
	}
	if (&Config{Workspace: root}).outside(permExec, "cat "+o+"/f") != nil {
		t.Error("refused without the settings")
	}
	if e := (&EngineImpl{}); e.permitRead(t.Context(), reads, "read", filepath.Join(other, "f")) == nil || e.permitRead(t.Context(), reads, "read", filepath.Join(root, "f")) != nil {
		t.Error("the read tool and @file")
	}
}

// Whoever asks: a skill, the task, or nobody.
func TestEffortCapHolds(t *testing.T) {
	cfg := &Config{Agent: &core.Agent{Model: "m"}, EffortCap: func(id string) string { return map[string]string{"m": "low"}[id] }}
	for _, want := range []string{"max", "low", "", "turbo", "MAX"} { // a level without a rank passes no limit (card #539)
		if cfg.effort = want; taskEffort(cfg) != "low" {
			t.Errorf("%q asked: %q", want, taskEffort(cfg))
		}
	}
	cfg.Agent.Model = "other"
	if cfg.effort = "max"; taskEffort(cfg) != "max" {
		t.Error("another model is capped")
	}
	if cfg.effort = "turbo"; taskEffort(cfg) != "turbo" {
		t.Error("a level of one's own without a limit")
	}
}
