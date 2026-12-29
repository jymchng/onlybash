package tui

import (
	"strings"
	"testing"
)

// A person whose terminal the daemon takes for a program is told, once.
func TestTerminalTakenForAProgram(t *testing.T) {
	m := update(t, newModel(Options{}), turnStartedMsg{taskID: "tsk_1", program: "OnlyBash takes this program for another"})
	m = update(t, m, turnStartedMsg{taskID: "tsk_2", program: "OnlyBash takes this program for another"})
	if n := strings.Count(strings.Join(m.history, ""), "takes this program"); n != 1 {
		t.Errorf("said %d times", n)
	}
}
