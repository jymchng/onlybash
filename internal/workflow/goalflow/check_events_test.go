package goalflow

import (
	"testing"
	"time"
)

// Two checks can end at the same time on a clock with coarse steps. The
// second result still has its event, and a new budget for the same result
// has none.
func TestCheckEventsAtTheSameTime(t *testing.T) {
	at := time.Unix(1, 0)
	with := func(r CheckResult) *Context {
		r.At = at
		return &Context{Goals: GoalList{Goals: []Goal{{ID: "gol_1", Check: &Check{Command: "true"}, CheckResult: &r}}}}
	}
	failed := with(CheckResult{Outcome: CheckFailed, ExitCode: 1, Failed: 1})
	for _, c := range []struct {
		name string
		next CheckResult
		want int
	}{
		{"passed", CheckResult{Outcome: CheckPassed}, 1},
		{"failed again", CheckResult{Outcome: CheckFailed, ExitCode: 1, Failed: 2}, 1},
		{"counts reset", CheckResult{Outcome: CheckFailed, ExitCode: 1}, 0},
	} {
		if evs := checkEvents(failed, with(c.next)); len(evs) != c.want {
			t.Errorf("%s: %d events, want %d", c.name, len(evs), c.want)
		}
	}
}
