package runtime_test

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #457: a fixed check refused a script, the person wrote "please go
// ahead", and it was refused again. Now the retry is a question to the person.
func TestGoAheadAfterAFixedRefusal(t *testing.T) {
	turn := func(modes *runtime.Modes, a *asker, typed bool, cmds ...string) ([]string, *testRun) {
		return blockRun(t, modes, func(c *runtime.Config) {
			if a != nil {
				a.set(c)
			}
			c.Judge = &runtime.Judge{Conversation: c.Session.ID, Typed: typed, Prompt: "Please go ahead."}
		}, cmds...)
	}
	modes, a := runtime.NewModes(), &asker{replies: []string{"Yes, this once"}}
	res, _ := turn(modes, a, true, "rm -rf d0")
	if len(a.asked) != 0 || !strings.Contains(res[0], "they are asked about it then") {
		t.Fatalf("the first refusal: asked %d, %s", len(a.asked), res[0])
	}
	// The model alone, or another agent's message, does not bring the question.
	turn(modes, a, false, "rm -rf d0", "touch y")
	if len(a.asked) != 0 {
		t.Fatal("asked without a word from the person")
	}
	_, tr := turn(modes, a, true, "ls", "rm -rf d0 # again", "rm -rf d1")
	if len(a.asked) != 1 || a.asked[0].Action != runtime.ActionAutoBlock || a.asked[0].TimeoutSeconds != 120 || !strings.HasPrefix(a.asked[0].Question, "rm -rf d0 # again\n") {
		t.Fatalf("asked %+v", a.asked)
	}
	if !ranCommand(tr, "rm -rf d0 # again") || removed(tr, 1) {
		t.Fatal("only what the person answered yes to runs")
	}

	// The words themselves allow nothing.
	modes = runtime.NewModes()
	turn(modes, nil, true, "rm -rf d0")
	if _, tr := turn(modes, &asker{}, true, "rm -rf d0"); removed(tr, 0) {
		t.Fatal("it ran without a yes")
	}
	// Nor do they last: three messages later the refusal is forgotten.
	modes, a = runtime.NewModes(), &asker{}
	turn(modes, a, true, "rm -rf d0")
	for range 3 {
		turn(modes, a, true, "ls")
	}
	if turn(modes, a, true, "rm -rf d1"); len(a.asked) != 0 {
		t.Fatalf("asked %+v", a.asked)
	}
}
