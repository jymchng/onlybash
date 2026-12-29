package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// What TestEveryCommandStarts in test/e2e found (card #522).

// `onlybash run --json hello` sent "hello --json" to the model.
func TestGlobalFlagsStayOutOfThePrompt(t *testing.T) {
	for line, want := range map[string]string{
		"run --json hello":                    "run --json hello",
		"--server u run hello there":          "run --server u hello there",
		"msg --json review hello":             "msg --json review hello",
		"--json agent get a":                  "agent get --json a",
		"--server u schedule list":            "schedule list --server u",
		"--json attach a b":                   "attach --json a b",
		"--token t --json session export s f": "session export --token t --json s f",
	} {
		if got := strings.Join(hoistGlobalFlags(strings.Fields(line)), " "); got != want {
			t.Errorf("%s: %s, want %s", line, got, want)
		}
	}
}

// --help behind any command prints a help that names no command that is not there.
func TestHelpOfEveryCommandWord(t *testing.T) {
	for _, args := range [][]string{{"completion", "bash", "--help"}, {"web", "link", "--help"}, {"web", "devices", "--help"}, {"kill", "--help"}} {
		var out, errs bytes.Buffer
		if code := runCLI(args, &out, &errs); code != exitOK || !strings.Contains(out.String()+errs.String(), "onlybash "+args[0]) {
			t.Errorf("%v: exit code %d\n%s%s", args, code, &out, &errs)
		}
	}
	if strings.Contains(mcpUsage, "mcp status") {
		t.Error("the help names `mcp status`, which there is not")
	}
	for cmd, word := range map[string]string{"auto-mode": "critique", "import": "claude", "daemon": "new-state"} {
		if got, _ := completeWords([]string{cmd}, ""); !slices.Contains(got, word) {
			t.Errorf("%s is not completed: %q", cmd+" "+word, got)
		}
	}
}
