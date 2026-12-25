package runtime

import (
	"strings"
	"testing"
)

func TestReadOnlyCommand(t *testing.T) {
	for cmd, want := range map[string]bool{
		"ls -la":                        true,
		"cat README.md | grep foo":      true,
		"git status && git diff HEAD~1": true,
		"git log --oneline -5":          true,
		"git branch --show-current":     true,
		"find . -name '*.go'":           true,
		"go vet ./...":                  true,
		"grep -rn x . 2>&1 >/dev/null":  true,
		"rm -rf build":                  false,
		"echo hi > out.txt":             false,
		"sed -i s/a/b/ f.go":            false,
		"find . -name x -delete":        false,
		"git commit -m x":               false,
		"git branch -D old":             false,
		"go build ./...":                false,
		"ls; rm x":                      false,
		"cat $(echo /etc/passwd)":       false,
		"env FOO=1 make":                false,
		"npm install":                   false,
		"FOO=1 ls":                      false,
		"LANG=C ls":                     true,
		"sort -o out in":                false,
		"sort -k2 -u in":                true,
		"git diff --output=x":           false,
		"uniq in out":                   false,
		"uniq -c in":                    true,
		"xxd -l 16 in":                  true,
	} {
		if got := readOnlyCommand(cmd, "/proj"); got != want {
			t.Errorf("readOnlyCommand(%q) = %v, want %v", cmd, got, want)
		}
	}
	own := &Config{Workspace: t.TempDir()}
	for cmd, want := range map[string]bool{"mkdir -p a/b && touch a/b/c": true, "cp a b": true, "rm a": true, "rm ../a": false, "mkdir x > log": true, "mkdir x > ../log": false} {
		if got := changesOwnFiles(own, cmd); got != want {
			t.Errorf("changesOwnFiles(%q) = %v, want %v", cmd, got, want)
		}
	}
	if p := commandPrefix("GOFLAGS=-x git status -s"); p != "GOFLAGS=-x git status" {
		t.Errorf("prefix = %q", p)
	}
}

// The arguments of a call are shown to whoever decides about it.
func TestPermissionQuestionShowsTheArguments(t *testing.T) {
	args := strings.Repeat("x", 2000) + " the end"
	if q, _ := permissionQuestion(permCall, "mcp__a__b", args, "it", "", nil); !strings.Contains(q.Question, args) {
		t.Errorf("cut: %q", q.Question)
	}
	if q, _ := permissionQuestion(permCall, "mcp__a__b", strings.Repeat("x", 20007), "it", "", nil); !strings.Contains(q.Question, "\n7 more characters are NOT SHOWN.") {
		t.Error("it does not say that something is missing")
	}
}
