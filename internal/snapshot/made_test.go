package snapshot

import (
	"slices"
	"testing"
)

// Card #457: in a project without .gitignore, /rewind counted and listed the
// files that Python wrote when the agent ran the tests.
func TestWhatToolsMakeIsNotCounted(t *testing.T) {
	made := []string{"__pycache__/a.cpython-312.pyc", "pkg/__pycache__/b.txt", "old.pyc", ".pytest_cache/v/x", "web/node_modules/dep/index.js", ".DS_Store"}
	for name, git := range map[string]bool{"a repository": true, "a plain folder": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if git {
				e.repo(map[string]string{"a.py": "one\n", "kept.pyc": "tracked\n"})
			} else {
				e.write("a.py", "one\n")
			}
			rec := e.turn("ses_a", "tsk_1", func() {
				e.write("a.py", "two\n")
				for _, n := range made {
					e.write(n, "made\n")
				}
			})
			if rec.Files != 1 || rec.Insertions != 1 || rec.Deletions != 1 {
				t.Fatalf("counted %d files +%d -%d", rec.Files, rec.Insertions, rec.Deletions)
			}
			res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
			if !slices.Equal(res.Restored, []string{"a.py"}) || len(res.Deleted) > 0 {
				t.Fatalf("restored %q, deleted %q", res.Restored, res.Deleted)
			}
			e.want("old.pyc", "made\n")
			if !git {
				return
			}
			// What git tracks is the project's, and .gitignore can take a rule back.
			e.write(".gitignore", "!*.pyc\n")
			if rec := e.turn("ses_a", "tsk_2", func() { e.write("kept.pyc", "new\n"); e.write("mine.pyc", "x\n") }); rec.Files != 2 {
				t.Fatalf("counted %d files, want kept.pyc and mine.pyc", rec.Files)
			}
		})
	}
}
