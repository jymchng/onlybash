package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// The first words of an answer are on their way when they come, not 30 ms
// later, and that costs one event at most (card #499).
func TestTheFirstWordsDoNotWait(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	fake := model.NewFake([]model.FakeTurn{{Text: "Hello there, you"}})
	fake.StreamChunk = 5
	run.cfg.Provider = fake
	during := ""
	fake.AfterStream = func() { during, _ = run.deltaText() }
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(during, "Hello") {
		t.Errorf("when the model had said all of it, %q was on its way", during)
	}
	if got, n := run.deltaText(); got != "Hello there, you" || n > 2 {
		t.Errorf("%q in %d events", got, n)
	}
}
