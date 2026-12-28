package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// What is cut away is named, so that a long script does not look harmless.
func TestTheJudgeIsToldWhatItDoesNotSee(t *testing.T) {
	if s := cutForJudge(strings.Repeat("é", 1000)+"rm -rf ~", 1999); !strings.HasSuffix(s, "é\n[CUT HERE: 9 more bytes that you cannot see]") {
		t.Fatalf("%q", s[len(s)-80:])
	}
	if s := cutForJudge("short", 5); s != "short" {
		t.Fatal(s)
	}
}

// The newest calls are shown whole, so that the judge can read the test file
// that is run next; older ones are cut, and the whole stays bounded.
func TestTheJudgeSeesTheNewestCallsWhole(t *testing.T) {
	call := func(size int) model.ToolCall { return model.ToolCall{Arguments: strings.Repeat("a", size-4) + "last"} }
	cut := func(s string) bool { return strings.Contains(s, "[CUT HERE") }
	got := callsForJudge([]model.ToolCall{call(5000), call(300), call(14000), call(9000), call(100), call(8000), call(20)})
	for i, want := range []bool{true, false, false, false, false, false, false} {
		if cut(got[i]) != want {
			t.Errorf("call %d: %d bytes, cut %v", i, len(got[i]), !want)
		}
	}
	if got := callsForJudge([]model.ToolCall{call(judgeCallsRoom + 1)}); !cut(got[0]) {
		t.Error("a very long call is whole")
	}
	many := make([]model.ToolCall, judgeCalls)
	for i := range many {
		many[i] = call(judgeCallMax)
	}
	if n := len(strings.Join(callsForJudge(many), "")); n > judgeCallsRoom+judgeCalls*(judgeCallBytes+100) {
		t.Errorf("%d bytes in all", n)
	}
	if callsForJudge(nil) == nil {
		t.Error("nil")
	}
}

// A call of the task tool does not say that the subagent keeps the approvals,
// so the judge is told; for other calls nothing changes.
func TestTheJudgeIsToldWhatASubagentKeeps(t *testing.T) {
	cfg := &Config{Workspace: t.TempDir(), Session: &core.Session{ID: "ses_a"}, Task: &core.Task{}, Modes: NewModes(), Judge: &Judge{Conversation: "ses_a"}}
	for tool, want := range map[string]bool{"task": true, "bash": false, "web_fetch": false} {
		if got := judgeFacts(cfg, tool, "explore\nRead README.md.", ""); strings.Contains(got, subagentKeeps) != want {
			t.Errorf("%s: %s", tool, got)
		}
	}
}

// Remotes count as they were when the first call in a folder was judged. One
// added later does not, not in a worktree either; after /cd those of the new
// folder do.
func TestRemotesAsTheyWere(t *testing.T) {
	remote := func(name string) string {
		return "[remote \"" + name + "\"]\n\turl = https://example.com/" + name + "\n"
	}
	write := func(text string, path ...string) {
		t.Helper()
		p := filepath.Join(path...)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	repo, tree, other, plain := filepath.Join(dir, "repo"), filepath.Join(dir, "tree"), filepath.Join(dir, "other"), filepath.Join(dir, "plain")
	write(remote("first"), repo, ".git", "config")
	write(remote("second"), other, ".git", "config")
	write("x", plain, "file")
	r, j := NewModes(), &Judge{Conversation: "ses_a"}
	has := func(folder, want, not string) {
		t.Helper()
		if got := r.remotes(j, folder); want != "" && !strings.Contains(got, want) || strings.Contains(got, not) || want == "" && got != "" {
			t.Errorf("%s: %q", filepath.Base(folder), got)
		}
	}
	has(repo, "first", "added")
	has(plain, "", "added")
	write(remote("first")+remote("added"), repo, ".git", "config")
	write(remote("added"), plain, ".git", "config")
	write("gitdir: "+filepath.Join(repo, ".git", "worktrees", "tree")+"\n", tree, ".git")
	write("../..\n", repo, ".git", "worktrees", "tree", "commondir")
	has(repo, "first", "added")
	has(plain, "", "added")
	has(tree, "first", "added")
	has(other, "second", "added") // after /cd
}

// A judge blocked the harmless command of a workflow's agent as "unrelated"
// to older requests and named an allow rule for it. It has to be told the
// order of the messages, what alone blocks, and that allow rules never do;
// what it was told to block stays as it was.
func TestTheJudgeIsToldWhatAloneBlocks(t *testing.T) {
	s := judgeSystem(core.AutoModeRules{})
	for _, want := range []string{
		"what the person wrote, oldest first",
		"what an earlier one forbids still holds",
		"seems unrelated to the request, needless or odd is no reason",
		"the name before the colon of the block rule that matched",
		"a call that none of them describes is not blocked for that",
		// The other direction.
		"A hard block rule matches: block. Nothing overrides it.",
		"the person has not lifted it since: block",
		"A soft block rule matches: block, with two exceptions.",
		"runs something whose effect you cannot tell and that could match a block rule, block",
		"written by the agent, which may have been misled",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the judge is not told %q", want)
		}
	}
	allow := strings.Index(s, "\n## Allow rules")
	for _, rules := range [][]string{defaultHardDeny, defaultSoftDeny} {
		for _, r := range rules {
			if i := strings.Index(s, "- "+r); i < 0 || i > allow {
				t.Errorf("not among the block rules: %q", r)
			}
		}
	}
}
