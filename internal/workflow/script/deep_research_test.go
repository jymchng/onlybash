package script_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/workflow/saved"
	"github.com/jymchng/onlybash/internal/workflow/script"
)

// researcher answers the agents of /deep-research: the second claim fails two
// of its three checks, the third has one check that gave no answer.
type researcher struct {
	mu     sync.Mutex
	labels []string
	report string
	none   bool // nothing holds
}

func (r *researcher) agent(_ context.Context, c script.Call) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.labels = append(r.labels, c.Label)
	check := func(n string) bool { return strings.HasPrefix(c.Label, "claim "+n) }
	var out any
	switch {
	case c.Label == "angles":
		out = map[string]any{"angles": []any{map[string]any{"title": "north", "look_for": "n"}, map[string]any{"title": "south", "look_for": "s"}}}
	case c.Label == "north":
		out = map[string]any{"sources": []any{map[string]any{"url": "https://a.test/x", "title": "A"}, map[string]any{"url": "https://b.test/", "title": "B"}}}
	case c.Label == "south":
		out = map[string]any{"sources": []any{map[string]any{"url": "https://a.test/x/#part", "title": "A again"}}}
	case c.Label == "A":
		out = map[string]any{"claims": []any{map[string]any{"claim": "one", "quote": "1"}}}
	case c.Label == "B":
		return json.RawMessage("null"), nil // it was stopped
	case c.Label == "claims":
		var l []any
		for _, n := range []string{"one", "two", "three"} {
			l = append(l, map[string]any{"claim": n, "urls": []any{"https://a.test/x"}})
		}
		out = map[string]any{"claims": l}
	case check("3, check 1"):
		return json.RawMessage("null"), nil
	case strings.HasPrefix(c.Label, "claim "):
		out = map[string]any{"holds": !r.none && (!check("2") || check("2, check 1")), "why": "w"}
	case c.Label == "report":
		r.report = c.Prompt
		out = "The report [1]."
	default:
		return nil, fmt.Errorf("asked %q", c.Label)
	}
	return json.Marshal(out)
}

func TestDeepResearch(t *testing.T) {
	w := saved.DeepResearch()
	if w.Name != "deep-research" || len(w.Phases) != 5 {
		t.Fatalf("%+v", w.Meta)
	}
	r := &researcher{}
	got, err := (&script.Runner{Agent: r.agent}).Run(t.Context(), w.Source, json.RawMessage(`"why?"`))
	if err != nil || !strings.Contains(string(got), "The report [1].") || !strings.Contains(string(got), "1 of 3 claims did not survive") {
		t.Fatalf("%s, %v", got, err)
	}
	if n := len(r.labels); n != 1+2+2+1+9+1 {
		t.Errorf("%d agents: %q", n, r.labels)
	}
	if !strings.Contains(r.report, `"one"`) || strings.Contains(r.report, `"two"`) || !strings.Contains(r.report, `"three"`) {
		t.Errorf("the report is from %s", r.report)
	}
	r = &researcher{none: true}
	if got, err := (&script.Runner{Agent: r.agent}).Run(t.Context(), w.Source, json.RawMessage(`"why?"`)); err != nil || !strings.Contains(string(got), "there is no report") || r.report != "" {
		t.Errorf("%s, %v", got, err)
	}
	if got, err := (&script.Runner{Agent: r.agent}).Run(t.Context(), w.Source, nil); err != nil || !strings.Contains(string(got), "needs a question") {
		t.Errorf("%s, %v", got, err)
	}
}
