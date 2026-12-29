package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func dollars(limit float64) *BudgetMeter {
	return NewMeter(core.ExecutionConfig{MaxBudgetUSD: limit}, time.Time{})
}

// Near its end a budget lets go what fits; the next goes when one is over. One
// alone goes in any case, and a cancelled run does not wait.
func TestBudgetAdmitsWhatFits(t *testing.T) {
	ctx, main := context.Background(), dollars(1)
	agent := func() *BudgetMeter { m := NewMeter(core.ExecutionConfig{}, time.Time{}); m.within = main; return m }
	if main.addAgent(0.75) != nil {
		t.Fatal("within the budget")
	}
	first, second := agent().admit(ctx, 0.1, 5), agent().admit(ctx, 0.1, 5)
	in := make(chan func())
	go func() { in <- agent().admit(ctx, 0.1, 5) }()
	select {
	case <-in:
		t.Fatal("0.75 and three times 0.10 under a limit of 1")
	case <-time.After(50 * time.Millisecond):
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	agent().admit(stopped, 0.1, 5)()
	_ = main.addAgent(0.05) // the first cost less than was expected
	first()
	first() // counts once
	third := <-in
	second()
	third()
	if main.flights.n != 0 || main.flights.usd != 0 {
		t.Errorf("%d under way at the end, $%g", main.flights.n, main.flights.usd)
	}
	agent().admit(ctx, 3, 5)() // more than is left, and nobody to wait for
}

// What is not known yet is taken from the replies that the budget paid, and
// before the first from the longest reply there can be.
func TestBudgetExpects(t *testing.T) {
	main := dollars(10)
	for _, c := range []struct{ last, most, want float64 }{{0, 4, 4}, {1, 4, 1}, {9, 4, 9}} {
		if _, got := tryAll([]*BudgetMeter{main}, c.last, c.most); got != c.want {
			t.Errorf("%+v: %g", c, got)
		}
		land([]*BudgetMeter{main}, c.want)
	}
	main.flights.replied(0.2)
	main.flights.replied(0.4)
	if _, got := tryAll([]*BudgetMeter{main}, 0, 4); got != 0.4 {
		t.Errorf("after two replies: %g", got)
	}
	if done := NewMeter(core.ExecutionConfig{}, time.Time{}).admit(context.Background(), 1, model.UsageCost(model.Usage{}, model.Pricing{})); done == nil {
		t.Error("without a budget")
	}
}
