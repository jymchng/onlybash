package runtime

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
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
		if _, _, got := tryAll([]*BudgetMeter{main}, c.last, c.most); got != c.want {
			t.Errorf("%+v: %g", c, got)
		}
		land([]*BudgetMeter{main}, c.want)
	}
	main.flights.replied(0.2)
	main.flights.replied(0.4)
	if _, _, got := tryAll([]*BudgetMeter{main}, 0, 4); got != 0.4 {
		t.Errorf("after two replies: %g", got)
	}
	if done := NewMeter(core.ExecutionConfig{}, time.Time{}).admit(context.Background(), 1, model.UsageCost(model.Usage{}, model.Pricing{})); done == nil {
		t.Error("without a budget")
	}
}

// Eight agents that spend from one budget until it is used up: one request at
// most goes beyond it. All that were under way then were billed.
func TestBudgetIsPassedByOneRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const each = 0.09
		main := dollars(1)
		var mu sync.Mutex
		billed, atOnce, most := 0.0, 0, 0
		var agents sync.WaitGroup
		for i := range 8 {
			agents.Go(func() {
				m := NewMeter(core.ExecutionConfig{}, time.Time{})
				m.within = main
				if i%2 == 0 { // or an agent of a workflow
					m.within, m.script = nil, main
				}
				for {
					landed := m.admit(t.Context(), each, each)
					if m.exhausted() != "" {
						landed()
						return
					}
					mu.Lock()
					billed += each // whatever becomes of it
					atOnce++
					most = max(most, atOnce)
					mu.Unlock()
					time.Sleep(time.Duration(i+1) * time.Second)
					mu.Lock()
					atOnce--
					mu.Unlock()
					_ = main.addAgent(each)
					landed()
				}
			})
		}
		agents.Wait()
		if billed <= 1 || billed > 1+each+1e-9 {
			t.Errorf("billed $%.2f of $1.00, with $%.2f for a request", billed, each)
		}
		if most < 2 {
			t.Error("they never worked side by side")
		}
		if main.flights.n != 0 || main.flights.usd != 0 {
			t.Errorf("%d under way at the end", main.flights.n)
		}
	})
}

// A request at a silent provider held all the others up for as long as it took.
func TestBudgetDoesNotWaitForEver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		main := dollars(1)
		silent := main.admit(t.Context(), 1, 1)
		began := time.Now()
		var mu sync.Mutex
		var after []time.Duration
		var waiting sync.WaitGroup
		for range 3 {
			waiting.Go(func() {
				landed := main.admit(t.Context(), 1, 1)
				mu.Lock()
				after = append(after, time.Since(began))
				mu.Unlock()
				time.Sleep(time.Hour) // the provider is silent for these too
				landed()
			})
		}
		waiting.Wait()
		for i, d := range after { // not all three at once
			if want := time.Duration(i+1) * flightPatience; d != want {
				t.Errorf("number %d went after %s, want %s", i+1, d, want)
			}
		}
		silent()
	})
}

// A compaction or a page that is read counts as under way too, by its size.
func TestBudgetOfARequestAside(t *testing.T) {
	cfg := &Config{Pricing: model.Pricing{InputPerMTok: 4}}
	st := &runState{meter: dollars(1)}
	landed := (&EngineImpl{}).admitAside(t.Context(), cfg, st, &model.Request{System: strings.Repeat("x", 400_000)})
	if f := &st.meter.flights; f.n != 1 || f.usd < 0.399 || f.usd > 0.401 {
		t.Errorf("%d under way, $%g", f.n, f.usd)
	}
	if landed(); st.meter.flights.n != 0 {
		t.Error("it is still under way")
	}
}
