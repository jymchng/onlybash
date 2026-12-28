package main

import (
	"bytes"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/tui"
)

// Every flag that restricts goes along to the other folder, with what its
// file said at the start; how the conversation began does not.
func TestMovedArgs(t *testing.T) {
	parse := func(args []string) *flag.FlagSet {
		fs := flag.NewFlagSet("", flag.ContinueOnError)
		var deny, allow toolRuleList
		var dirs dirList
		var tools optionalString
		for _, n := range []string{"disallowed-tools", "disallowedTools"} {
			fs.Var(&deny, n, "")
		}
		fs.Var(&allow, "allowed-tools", "")
		fs.Var(&dirs, "add-dir", "")
		fs.Var(&tools, "tools", "")
		for _, n := range []string{"bare", "strict-mcp-config", "require-hooks", "c", "resume", "dangerously-skip-permissions"} {
			fs.Bool(n, false, "")
		}
		for _, n := range []string{"settings", "setting-sources", "server", "name", "permission-mode", "mcp-config", "system-prompt", "a-new-flag"} {
			fs.String(n, "", "")
		}
		(&goalFlowFlags{}).register(fs)
		opts, _, _ := conversationArgs(fs, args)
		if err := fs.Parse(opts); err != nil {
			t.Fatal(err)
		}
		return fs
	}
	dir := t.TempDir()
	fs := parse([]string{"--bare", "--strict-mcp-config", "--require-hooks", "--tools", "", "--setting-sources", "user", "--a-new-flag", "x",
		"--settings", "rules.json", "-c", "--name", "n", "--permission-mode", "auto", "--dangerously-skip-permissions", "--goal-max", "do it"})
	e := &tui.MovedError{SessionID: "ses_1", Denied: []string{"Bash(rm *)", "WebFetch"}, AddDirs: []string{dir, dir, filepath.Join(dir, "gone")}}
	args := movedArgs(fs, e, movedFlags{settings: `{"permissions":{"deny":["Read(./x)"]}}`, mcpConfig: `{}`})
	got := parse(args)
	for name, want := range map[string]string{
		"bare": "true", "strict-mcp-config": "true", "require-hooks": "true", "setting-sources": "user", "a-new-flag": "x", "server": "", "tools": "",
		"settings": `{"permissions":{"deny":["Read(./x)"]}}`, "mcp-config": `{"mcpServers":{}}`, "disallowed-tools": "Bash(rm *) WebFetch",
	} {
		if v := got.Lookup(name).Value.String(); v != want {
			t.Errorf("--%s: %q", name, v)
		}
		if !flagVisited(got, name) {
			t.Errorf("--%s is gone", name)
		}
	}
	for _, name := range []string{"c", "name", "permission-mode", "dangerously-skip-permissions", "goal-max"} {
		if flagVisited(got, name) {
			t.Errorf("--%s went along", name)
		}
	}
	if dirs := *got.Lookup("add-dir").Value.(*dirList); !slices.Equal(dirs, []string{dir}) {
		t.Errorf("folders: %q", dirs)
	}
	if _, _, id := conversationArgs(got, args); id != "ses_1" {
		t.Errorf("session %q", id)
	}
	// --resume NAME with a prompt, of another worktree (card #466).
	e = &tui.MovedError{SessionID: "ses_1", Resumed: true, Prompt: "--now go on"}
	args = movedArgs(fs, e, movedFlags{})
	if _, prompt, id := conversationArgs(got, args); id != "ses_1" || prompt != "--now go on" || !flagVisited(parse(args), "goal-max") {
		t.Errorf("session %q, prompt %q, %q", id, prompt, args)
	}
}

func TestAskToMove(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Skipf("%v %s", err, out)
	}
	if ok, _, err := askToMove(t.TempDir(), nil, io.Discard); !ok || err != nil {
		t.Errorf("a folder with nothing to ask about: %v %v", ok, err)
	}
	if ok, _, err := askToMove(dir, nil, io.Discard); ok || err != nil {
		t.Errorf("an unknown repository without a question: %v %v", ok, err)
	}
	var out bytes.Buffer
	for _, answer := range []string{"n\n", "", "y\n"} {
		ok, _, err := askToMove(dir, strings.NewReader(answer), &out)
		if ok != (answer == "y\n") || err != nil {
			t.Errorf("%q: %v %v", answer, ok, err)
		}
	}
	if ok, _, _ := askToMove(dir, nil, io.Discard); !ok || !config.TrustedRepository(dir) {
		t.Error("the yes was not kept")
	}
	if !strings.Contains(out.String(), "is a git repository you have not trusted yet") {
		t.Errorf("%s", out.String())
	}
}

// The old folder's variables go: the shell's values are back before the new
// folder's are set.
func TestEnterFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("CD_TEST_MINE", "mine")
	t.Cleanup(func() { _ = os.Unsetenv("CD_TEST_A") })
	old := loadedConfig
	t.Cleanup(func() { loadedConfig = old })
	(&config.Settings{Env: map[string]string{"CD_TEST_A": "old", "CD_TEST_MINE": "old"}}).ApplyEnv()
	next := t.TempDir()
	if err := enterFolder(next); err != nil {
		t.Fatal(err)
	}
	if a, ok := os.LookupEnv("CD_TEST_A"); ok || os.Getenv("CD_TEST_MINE") != "mine" {
		t.Errorf("%q %q", a, os.Getenv("CD_TEST_MINE"))
	}
	t.Cleanup(config.LeaveFolder)
	(&config.Settings{Env: map[string]string{"CD_TEST_A": "new"}}).ApplyEnv()
	if a := os.Getenv("CD_TEST_A"); a != "new" {
		t.Errorf("%q", a)
	}
	if wd, _ := os.Getwd(); wd != next {
		t.Errorf("in %s, not %s", wd, next)
	}
}
