package script_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/workflow/script"
)

// recorder runs scripts and keeps what the next run needs.
type recorder struct {
	mu    sync.Mutex
	asked []string
	saved []script.Answer
}

func (r *recorder) runner(from *recorder, agent func(prompt string) (any, error)) script.Runner {
	out := script.Runner{
		Answered: func(a script.Answer) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.saved = append(r.saved, a)
		},
		Agent: func(_ context.Context, c script.Call) (json.RawMessage, error) {
			r.mu.Lock()
			r.asked = append(r.asked, c.Prompt)
			r.mu.Unlock()
			time.Sleep(time.Duration(rand.IntN(4000)) * time.Microsecond)
			v, err := agent(c.Prompt)
			if err != nil {
				return nil, err
			}
			return json.Marshal(v)
		},
	}
	if from != nil {
		out.Saved = from.saved
	}
	return out
}

func did(p string) (any, error) { return "(" + p + ")", nil }

// Agents that answer in any order: a second run asks none of them again and
// comes to the same end, though the later calls' numbers depend on the order.
func TestReplayAsksNobodyAgain(t *testing.T) {
	const body = `const seen = []
const all = await pipeline([1,2,3,4,5,6,7,8], async x => { const a = await agent('read ' + x); seen.push(x); return a }, a => agent('check ' + a), a => agent('sort ' + a, {label: a}))
return [seen, all, await agent('end ' + seen)]`
	for range 10 {
		var first, second recorder
		want, err := run(t, first.runner(nil, did), body, "")
		if err != nil {
			t.Fatal(err)
		}
		got, err := run(t, second.runner(&first, did), body, "")
		if err != nil || got != want || len(second.asked) != 0 {
			t.Fatalf("asked again: %q\n%s\n%s %v", second.asked, want, got, err)
		}
		if fmt.Sprint(first.saved) != fmt.Sprint(second.saved) {
			t.Fatal("the second run's answers are not what a third needs")
		}
	}
}

func TestReplayUpToTheChange(t *testing.T) {
	const old = "return [await agent('A'), await agent('B'), await agent('C'), await agent('D')]"
	for _, c := range []struct {
		name, body string
		asked      []string
	}{
		{"another order", "return [await agent('A'), await agent('C'), await agent('B'), await agent('D')]", []string{"C", "B", "D"}},
		{"another option", "return [await agent('A'), await agent('B', {model: 'x'}), await agent('C')]", []string{"B", "C"}},
		{"one more at the end", old[:len(old)-1] + ", await agent('E')]", []string{"E"}},
		{"another phase only", "phase('new'); " + old, nil},
		{"all at the same time", "return parallel(['A','B','C','D','E'].map(x => () => agent(x)))", []string{"E"}},
	} {
		var first, second recorder
		if _, err := run(t, first.runner(nil, did), old, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := run(t, second.runner(&first, did), c.body, ""); err != nil || !slices.Equal(second.asked, c.asked) {
			t.Errorf("%s: asked %q, want %q (%v)", c.name, second.asked, c.asked, err)
		}
	}
}

// What failed runs again; answers whose calls depend on it, and on what comes
// instead, hold up nothing.
func TestReplayAfterAFailure(t *testing.T) {
	const body = `return await pipeline(['a','b','c'], x => agent(x), x => agent('then ' + x))`
	for range 10 {
		var first, second recorder
		if _, err := run(t, first.runner(nil, func(p string) (any, error) {
			if p == "b" {
				return nil, errors.New("no")
			}
			return did(p)
		}), body, ""); err != nil {
			t.Fatal(err)
		}
		got, err := run(t, second.runner(&first, did), body, "")
		if want := `["(then (a))","(then (b))","(then (c))"]`; err != nil || got != want {
			t.Fatalf("%s %v", got, err)
		}
		if slices.Contains(second.asked, "a") || slices.Contains(second.asked, "c") || !slices.Contains(second.asked, "b") {
			t.Fatalf("asked %q", second.asked)
		}
	}
}
