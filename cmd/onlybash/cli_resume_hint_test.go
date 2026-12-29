package main

import (
	"bytes"
	"flag"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/tui"
)

func TestResumeHint(t *testing.T) {
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	var b bool
	var s string
	var d optionalValue
	for _, n := range []string{"resume", "c", "strict-mcp-config", "dangerously-skip-permissions"} {
		fs.BoolVar(&b, n, false, "")
	}
	for _, n := range []string{"model", "token", "settings", "add-dir", "server", "n", "effort", "goal-max", "plugin-url"} {
		fs.StringVar(&s, n, "", "")
	}
	fs.Var(&d, "debug", "")
	fs.Var(&d, "worktree", "")
	end := tui.Quit{SessionID: "ses_1", Turned: true}
	for _, c := range []struct{ args, dir, name, want string }{
		{"", "", "", "onlybash --resume ses_1"},
		{"--resume --debug=api --strict-mcp-config", "", "", "onlybash --debug=api --strict-mcp-config --resume ses_1"},
		// What the conversation keeps itself, a secret, and how it began.
		{"--model|gpt|--token|SECRET|--token=SECRET|-c|-n|a name|--worktree=x|--server=", "", "", "onlybash --resume ses_1"},
		{"--settings|{\"a\": 'b'}|--add-dir|/a b|--effort|high|--dangerously-skip-permissions", "", "",
			`onlybash --settings '{"a": '\''b'\''}' --add-dir '/a b' --effort high --dangerously-skip-permissions --resume ses_1`},
		{"--plugin-url|https://a.b/x.zip|--plugin-url|https://a.b/y.zip?key=SECRET", "", "", "onlybash --plugin-url https://a.b/x.zip --resume ses_1"},
		{"", "/other place", "", "cd '/other place' && onlybash --resume ses_1"},
		{"", "", "my-tool", "my-tool --resume ses_1"},
		{"", "", "rm -rf x;", "onlybash --resume ses_1"},
		{"", "", "-x", "onlybash --resume ses_1"},
	} {
		t.Setenv(envvar.ResumeHintCommand, c.name)
		sep := "|"
		if !strings.Contains(c.args, "|") {
			sep = " "
		}
		var args []string
		if c.args != "" {
			args = strings.Split(c.args, sep)
		}
		var out bytes.Buffer
		sayHowToResume(&out, fs, args, c.dir, end)
		if got, want := out.String(), "Resume this session with: "+c.want+"\n"; got != want {
			t.Errorf("%s:\n got %swant %s", c.args, got, want)
		}
	}
	var out bytes.Buffer
	sayHowToResume(&out, fs, nil, "", tui.Quit{SessionID: "ses_1"})
	sayHowToResume(&out, fs, nil, "", tui.Quit{Turned: true})
	if out.Len() != 0 {
		t.Errorf("without a turn: %q", out.String())
	}
	sayHowToResume(&out, fs, nil, "", tui.Quit{SessionID: "ses_1", Turned: true, GoesOn: "the turn, 1 shell"})
	if !strings.HasPrefix(out.String(), "Goes on in the background: the turn, 1 shell\n") {
		t.Errorf("what goes on: %q", out.String())
	}
}
