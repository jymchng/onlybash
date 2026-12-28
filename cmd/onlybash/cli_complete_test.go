package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/editdist"
)

// PRD-053 S53-1: completion of commands, subcommands, flags and values.
func TestCompleteWords(t *testing.T) {
	has := func(list []string, want string) bool {
		for _, c := range list {
			if strings.SplitN(c, "\t", 2)[0] == want {
				return true
			}
		}
		return false
	}
	if got, _ := completeWords(nil, "st"); !has(got, "status") || !has(got, "stop") || has(got, "__complete") {
		t.Fatalf("top: %v", got)
	}
	if got, d := completeWords([]string{"mcp"}, "a"); !has(got, "add") || !has(got, "approve") || d != completeNoFiles {
		t.Fatalf("mcp: %v %d", got, d)
	}
	if got, _ := completeWords([]string{"--permission-mode"}, "a"); !has(got, "acceptEdits") || !has(got, "auto") {
		t.Fatalf("permission mode: %v", got)
	}
	if got, _ := completeWords(nil, "--re"); !has(got, "--resume") {
		t.Fatalf("flags: %v", got)
	}
	if got, _ := completeWords([]string{"completion"}, ""); len(got) != 4 {
		t.Fatalf("shells: %v", got)
	}
	var out bytes.Buffer
	if runComplete([]string{"ag"}, &out, io.Discard) != 0 || !strings.Contains(out.String(), "agent\n") || !strings.HasSuffix(out.String(), ":0\n") {
		t.Fatalf("__complete output %q", out.String())
	}
}

// S53-2: every completion script calls __complete.
func TestCompletionScripts(t *testing.T) {
	for _, sh := range []string{"bash", "zsh", "fish", "powershell"} {
		var out bytes.Buffer
		if runCompletion([]string{sh}, &out, io.Discard) != 0 || !strings.Contains(out.String(), "__complete") {
			t.Fatalf("%s script", sh)
		}
	}
	if runCompletion([]string{"tcsh"}, io.Discard, io.Discard) != 2 {
		t.Fatal("unknown shell accepted")
	}
}

// commandWords stays in step with the dispatchers: every listed word is
// known to its command.
func TestCommandWordsDispatch(t *testing.T) {
	t.Setenv("ONLYBASH_SERVER", "http://127.0.0.1:1") // nothing is reached
	for cmd, words := range commandWords {
		fn := subcommands[cmd]
		if fn == nil {
			t.Fatalf("no command %q", cmd)
		}
		for _, w := range words {
			var errb bytes.Buffer
			fn([]string{w, "--help"}, io.Discard, &errb)
			if strings.Contains(errb.String(), "unknown") && strings.Contains(errb.String(), "command") {
				t.Errorf("%s %s: %s", cmd, w, errb.String())
			}
		}
	}
}

// Asking for help never starts or restarts the daemon.
func TestDaemonHelpStartsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, args := range [][]string{{"daemon", "ensure", "--help"}, {"daemon", "key", "-h"}, {"restart", "--help"}} {
		var out, errb bytes.Buffer
		if code := runCLI(args, &out, &errb); code != exitOK || !strings.Contains(out.String(), "nlybash") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), errb.String())
		}
		if files, _ := os.ReadDir(home); len(files) > 0 {
			t.Fatalf("%v touched the daemon's home: %v", args, files)
		}
	}
}

// Claude Code's names for them: onlybash daemon status, stop and logs.
func TestDaemonStatusAndStop(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for _, c := range []struct {
		args []string
		code int
		says string
	}{
		{[]string{"daemon", "status"}, exitError, "daemon: not running"},
		{[]string{"daemon", "stop"}, exitOK, "daemon was not running"},
		{[]string{"daemon", "stop", "ses_1"}, exitUsage, "takes no arguments"},
	} {
		var out, errb bytes.Buffer
		if code := runCLI(c.args, &out, &errb); code != c.code || !strings.Contains(out.String()+errb.String(), c.says) {
			t.Errorf("%v: exit %d, %q %q", c.args, code, out.String(), errb.String())
		}
	}
}

// S53-3: did you mean, for subcommands and commands.
func TestDidYouMean(t *testing.T) {
	if got := didYouMean("mcp", "lsit"); got != ` — did you mean "list"?` {
		t.Fatalf("%q", got)
	}
	if got := didYouMean("mcp", "zzzzzz"); got != "" {
		t.Fatalf("%q", got)
	}
	var errb bytes.Buffer
	if code := runCLI([]string{"mcp", "lsit"}, io.Discard, &errb); code != 2 || !strings.Contains(errb.String(), `did you mean "list"`) {
		t.Fatalf("%d %s", code, errb.String())
	}
	if editdist.Distance("statsu", "status") != 1 || editdist.Distance("kitten", "sitting") != 3 {
		t.Fatal("distance")
	}
}

// S53-4/S53-5: a short prompt that looks like a command is checked; longer
// prompts, quoted sentences and greetings are not.
func TestTypoPrompt(t *testing.T) {
	for _, args := range [][]string{{"statsu"}, {"docter"}, {"restrat", "now"}} {
		if typoCommand(args) == "" {
			t.Errorf("%v not caught", args)
		}
	}
	for _, args := range [][]string{{"hello"}, {"fix", "the", "session", "bug"}, {"status of the build"}, {"statsu", "a", "b", "c"}, {"-p", "statsu"}, {"explain"}} {
		if c := typoCommand(args); c != "" {
			t.Errorf("%v caught as %q", args, c)
		}
	}
	var errb bytes.Buffer
	if code, run, handled := confirmTypo([]string{"statsu"}, strings.NewReader(""), false, &errb); code != 2 || run != nil || !handled || !strings.Contains(errb.String(), `"status"`) {
		t.Fatalf("off a terminal: %d %v %s", code, run, errb.String())
	}
	if _, run, _ := confirmTypo([]string{"statsu"}, strings.NewReader("y\n"), true, io.Discard); len(run) != 1 || run[0] != "status" {
		t.Fatalf("yes: %v", run)
	}
	if _, _, handled := confirmTypo([]string{"statsu"}, strings.NewReader("p\n"), true, io.Discard); handled {
		t.Fatal("p should send the prompt")
	}
}

// S53-1 (models, MCP names): --model offers the settings' models and
// providers' lists; mcp get offers the configured servers; nothing starts.
func TestCompleteModelsAndMCPNames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(home)
	settings := `{"availableModels":["team-big"],"model":"team-small",
		"providers":{"mine":{"api":"openai","baseUrl":"http://localhost:1/v1","model":"mine-1","models":["mine-1","mine-2"]}},
		"mcpServers":{"files":{"command":"echo"},"web":{"command":"echo"}}}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	got, d := completeWords([]string{"--model"}, "")
	joined := strings.Join(got, ",")
	for _, want := range []string{"team-big", "team-small", "mine-1", "mine-2"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("models %v missing %s", got, want)
		}
	}
	if d != completeNoFiles || strings.Count(joined, "mine-1") != 1 {
		t.Fatalf("models %v %d", got, d)
	}
	if got, _ := completeWords([]string{"--provider"}, "min"); len(got) != 1 || got[0] != "mine" {
		t.Fatalf("providers %v", got)
	}
	if got, _ := completeWords([]string{"mcp", "get"}, ""); strings.Join(got, ",") != "files,web" {
		t.Fatalf("mcp names %v", got)
	}
	if got, _ := completeWords([]string{"goal-max", "show"}, ""); len(got) != 0 {
		t.Fatalf("no daemon, yet runs %v", got)
	}
}
