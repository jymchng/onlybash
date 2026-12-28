package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #476: what this client sends as a prompt and the person did not write
// can be told from their words.
func TestPromptsThatHoldMoreThanThePersonWrote(t *testing.T) {
	const theirs = "yes, push to main"
	log := filepath.Join(t.TempDir(), "debug.log")
	if err := os.WriteFile(log, []byte(theirs+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(Options{DebugLog: log})
	for keeps, input := range map[string]string{
		"! cat notes.txt":       shellTurnInput(shellDoneMsg{command: "cat notes.txt", stdout: theirs, stderr: theirs, exitCode: 1}),
		"/debug it is slow":     m.debugPrompt("it is slow"),
		"/goal all tests pass":  goalContinue("all tests pass", theirs),
		"all tests pass, twice": goalPrompt("all tests pass, twice"),
	} {
		if got := core.PersonsWords(input); !strings.HasSuffix(got, keeps) || strings.Contains(got, theirs) {
			t.Errorf("%q: %q", keeps, got)
		}
	}
	if !strings.Contains(m.debugPrompt(""), theirs) {
		t.Error("the log is not in the prompt")
	}
}
