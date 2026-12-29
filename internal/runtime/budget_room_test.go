package runtime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// Agents that share a budget went beyond it by a request each: all that were
// under way when it was used up are billed. Now it is one at most.
func TestBudgetHasRoomForOneMore(t *testing.T) {
	m := NewMeter(core.ExecutionConfig{MaxBudgetUSD: 1}, time.Now())
	inner := NewMeter(core.ExecutionConfig{}, time.Now()) // of an agent, which has no budget of its own
	inner.within = m
	const each = 0.09
	var mu sync.Mutex
	billed, atOnce, most := 0.0, 0, 0
	var agents sync.WaitGroup
	for range 8 {
		agents.Go(func() {
			for {
				leave, err := inner.enter(t.Context(), each, time.Minute)
				if err != nil {
					if !errors.Is(err, ErrBudgetExceeded) || !strings.Contains(err.Error(), "of its $1.00") {
						t.Error(err)
					}
					return
				}
				mu.Lock()
				billed += each // whatever becomes of it
				atOnce++
				most = max(most, atOnce)
				mu.Unlock()
				time.Sleep(time.Millisecond)
				mu.Lock()
				atOnce--
				mu.Unlock()
				err = m.addAgent(each)
				leave()
				if err != nil {
					return
				}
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
	if m.room.n != 0 || m.room.usd != 0 {
		t.Errorf("%+v is left", m.room.n)
	}
}

func TestBudgetRoomEnds(t *testing.T) {
	m := NewMeter(core.ExecutionConfig{MaxBudgetUSD: 1}, time.Now())
	first, err := m.enter(t.Context(), 2, time.Minute) // alone it may begin, whatever it costs
	if err != nil {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancelCause(t.Context())
	stop(errors.New("stopped"))
	if _, err := m.enter(stopped, 1, time.Minute); err == nil || err.Error() != "stopped" {
		t.Errorf("%v", err)
	}
	// One that waits for a provider holds up the others for a time only.
	second, err := m.enter(t.Context(), 1, time.Millisecond)
	if err != nil || m.room.n != 2 {
		t.Errorf("%v, %d under way", err, m.room.n)
	}
	first()
	first()
	second()
	if m.room.n != 0 {
		t.Errorf("%d under way", m.room.n)
	}
	free := NewMeter(core.ExecutionConfig{}, time.Now())
	if leave, err := free.enter(t.Context(), 5, time.Minute); err != nil || free.room.n != 0 {
		t.Errorf("without a budget: %v", err)
	} else {
		leave()
	}
}

// What a run is asked to pay for is counted by what the last request cost, or
// by its size.
func TestBudgetRoomOfARun(t *testing.T) {
	cfg := &Config{Pricing: model.Pricing{InputPerMTok: 4}}
	st := &runState{meter: NewMeter(core.ExecutionConfig{MaxBudgetUSD: 1}, time.Now())}
	e := &EngineImpl{}
	req := &model.Request{System: strings.Repeat("x", 400_000)}
	for expected, want := range map[float64]float64{0: 0.4, 0.25: 0.25} {
		leave, err := e.enterBudget(t.Context(), cfg, st, req, expected)
		if err != nil || st.meter.room.usd < want-1e-9 || st.meter.room.usd > want+1e-9 {
			t.Errorf("$%v expected: %v, $%v", expected, err, st.meter.room.usd)
		}
		leave()
	}
	// An agent of a workflow has the budget of the turn that started that.
	mine := st.meter
	st.meter = NewMeter(core.ExecutionConfig{}, time.Now())
	leave, err := e.enterBudget(withScript(t.Context(), scriptScope{room: mine}), cfg, st, req, 0.25)
	if err != nil || mine.room.n != 1 {
		t.Errorf("in a workflow: %v, %d", err, mine.room.n)
	}
	leave()
}
