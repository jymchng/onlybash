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

type m = map[string]any

// researcher answers the agents of /deep-research by their labels, and counts
// them and the model turns they may take.
type researcher struct {
	mu      sync.Mutex
	labels  []string
	prompts map[string]string
	turns   int
	answer  func(c script.Call) any // nil: it was stopped
}

func (r *researcher) agent(_ context.Context, c script.Call) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.prompts == nil {
		r.prompts = map[string]string{}
	}
	r.labels, r.prompts[c.Label], r.turns = append(r.labels, c.Label), c.Prompt, r.turns+c.MaxTurns
	return json.Marshal(r.answer(c))
}

func (r *researcher) research(t *testing.T, args any) string {
	t.Helper()
	in, _ := json.Marshal(args)
	got, err := (&script.Runner{Agent: r.agent}).Run(t.Context(), saved.DeepResearch().Source, in)
	if err != nil {
		t.Fatal(err)
	}
	var out string
	if json.Unmarshal(got, &out) != nil {
		t.Fatalf("no text: %s", got)
	}
	return out
}

const (
	go1  = "https://go.dev/blog/go1"
	when = "When was Go first announced, and when was Go 1 released?"
)

// goHistory plays a real run: a page about Go 1 only, and a model that knows
// the year of the first announcement and slips it in wherever it can.
func goHistory(c script.Call) any {
	switch c.Label {
	case "angles":
		return m{"angles": []m{{"title": "history", "look_for": "h"}}}
	case "history":
		return m{"sources": []m{{"url": go1, "title": "Go version 1 is released"}}}
	case "Go version 1 is released":
		return m{"claims": []m{{"claim": "Go 1 was released on 28 March 2012.", "quote": "28 March 2012"}, {"claim": "Go was first announced in 2009.", "quote": "Go"}}}
	case "claims":
		if !strings.Contains(string(c.Schema), "numbers") { // the script before this test
			return m{"claims": []m{{"claim": "Go was announced in 2009 and Go 1 was released in 2012.", "urls": []string{go1}}}}
		}
		return m{"claims": []m{{"numbers": []int{1}, "claim": "Go was announced in 2009 and Go 1 was released in 2012."}, {"numbers": []int{2}}}}
	case "claim 1, check 1":
		return m{"holds": true, "pages": []m{{"url": go1 + "/", "states": "all"}}, "why": "dated so"}
	case "claim 2, check 1":
		return m{"pages": []m{{"url": go1, "states": "nothing"}}, "why": "it is true, but not on this page"}
	case "report":
		if len(c.Schema) == 0 {
			return "Go was announced in 2009, and Go 1 released in 2012 [1]."
		}
		return m{"sentences": []m{{"sentence": "Go 1 was released on 28 March 2012.", "claims": []int{1}}, {"sentence": "Go itself was announced in 2009.", "claims": []int{1}},
			{"sentence": "It is popular.", "claims": []int{}}, {"sentence": "It is old.", "claims": []int{7}}}, "unanswered": []string{"when Go was first announced"}}
	case "last look":
		return m{"say_more": []int{2}}
	}
	return m{"holds": true, "contradicted": false, "only_partly_supported": false, "why": "nothing against it"}
}

func TestDeepResearchCitesOnlyWhatAPageSays(t *testing.T) {
	r := &researcher{answer: goHistory}
	want := "Go 1 was released on 28 March 2012. [1]\n\nNot answered by the sources:\n- when Go was first announced\n\n" +
		"Not confirmed, and so not part of the answer:\n- Go was first announced in 2009. (its pages do not say it)\n\nSources:\n[1] Go version 1 is released: " + go1
	if got := r.research(t, when); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if p := r.prompts["report"]; strings.Contains(p, "2009") {
		t.Errorf("the writer is told of a claim that was left out: %s", p)
	}
	// A check that knows the question finds that a page answers only a part of it.
	if p := r.prompts["claim 1, check 1"]; strings.Contains(p, when) || !strings.Contains(p, "Go 1 was released on 28 March 2012.") {
		t.Errorf("the check is asked %s", p)
	}
	// Without the last look nobody has read the sentences: the claims stand
	// there in their own words.
	r = &researcher{answer: func(c script.Call) any {
		if c.Label == "last look" {
			return nil
		}
		return goHistory(c)
	}}
	if got := r.research(t, when); !strings.HasPrefix(got, "Confirmed:\n- Go 1 was released on 28 March 2012. [1]\n\nNot answered") {
		t.Errorf("got\n%s", got)
	}
}

// A claim is dropped when any check finds a part of it unsupported, and only
// the pages that state it are cited.
func TestDeepResearchChecks(t *testing.T) {
	const a, b = "https://a.test/x", "https://b.test/"
	for name, c := range map[string]struct {
		pages    []m
		other    any
		has, not string
	}{
		"one page of two": {[]m{{"url": a, "states": "part"}, {"url": b, "states": "all"}}, m{"why": ""}, "x is 1. [1]\n\nSources:\n[1] B: " + b, "A: "},
		"a part":          {[]m{{"url": a, "states": "part"}, {"url": b, "states": "nothing"}}, m{"why": ""}, "x is 1. (its pages say only a part of it)", "Sources"},
		"a part, later":   {[]m{{"url": a, "states": "all"}}, m{"only_partly_supported": true, "why": ""}, "x is 1. (a check found only a part of it supported)", "Sources"},
		"contradicted":    {[]m{{"url": a, "states": "all"}}, m{"contradicted": true, "why": ""}, "x is 1. (other sources contradict it)", "Sources"},
		"not checked":     {[]m{{"url": a, "states": "unreadable"}}, m{"why": ""}, "x is 1. (it could not be checked)", "Sources"},
		"another page":    {[]m{{"url": "https://c.test/", "states": "all"}}, m{"why": ""}, "x is 1. (it could not be checked)", "c.test"},
		"no second check": {[]m{{"url": a, "states": "all"}}, nil, "x is 1. [1]\n\nSources:\n[1] A: " + a, "Not confirmed"},
	} {
		r := &researcher{answer: func(call script.Call) any {
			switch call.Label {
			case "angles":
				return nil // the question itself is the angle then
			case "the question":
				return m{"sources": []m{{"url": a, "title": "A"}, {"url": b, "title": "B"}, {"url": a + ".html#part", "title": "A again"}}}
			case "A", "B":
				return m{"claims": []m{{"claim": "x is 1.", "quote": "1"}}}
			case "claims":
				return m{"claims": []m{{"numbers": []int{1, 2, 9}}, {"numbers": []int{2}}}}
			case "claim 1, check 1":
				return m{"pages": c.pages, "why": ""}
			case "claim 1, check 2":
				return c.other
			}
			return nil // no report either
		}}
		if got := r.research(t, "x?"); !strings.Contains(got, c.has) || strings.Contains(got, c.not) {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

// The question before the start says what a size may cost: what the script
// really starts when every agent gives as much as it can.
func TestDeepResearchSizes(t *testing.T) {
	w := saved.DeepResearch()
	if w.Name != "deep-research" || len(w.Phases) != 5 {
		t.Fatalf("%+v", w.Meta)
	}
	for _, c := range []struct {
		args any
		size string
	}{{"why?", "normal"}, {" --size small why?", "small"}, {"--size=small why?", "small"}, {"small: why?", "small"}, {m{"question": "why?"}, "normal"}} {
		n := 0
		r := &researcher{answer: func(c script.Call) any {
			l := func(n int, f func(i int) m) (out []m) {
				for i := range n {
					out = append(out, f(i+1))
				}
				return out
			}
			switch {
			case c.Label == "angles":
				return m{"angles": l(99, func(i int) m { return m{"title": fmt.Sprint("angle ", i), "look_for": "x"} })}
			case strings.HasPrefix(c.Label, "angle "):
				return m{"sources": l(9, func(int) m {
					n++
					return m{"url": fmt.Sprintf("https://x.test/%d", n), "title": fmt.Sprint("page ", n)}
				})}
			case strings.HasPrefix(c.Label, "page "):
				return m{"claims": l(9, func(i int) m { return m{"claim": c.Label + fmt.Sprint(" claim ", i), "quote": "q"} })}
			case c.Label == "claims":
				return m{"claims": l(99, func(i int) m { return m{"numbers": []int{i}} })}
			case strings.HasSuffix(c.Label, "check 1"):
				u := c.Prompt[strings.Index(c.Prompt, "Its pages: ")+11:]
				return m{"pages": []m{{"url": u[:strings.IndexByte(u, '\n')], "states": "all"}}, "why": ""}
			case c.Label == "report":
				return m{"sentences": []m{{"sentence": "s", "claims": []int{1}}}, "unanswered": []string{}}
			case c.Label == "last look":
				return m{"say_more": []int{}}
			}
			return m{"why": ""}
		}}
		r.research(t, c.args)
		in, _ := json.Marshal(c.args)
		s, ok := w.Research(in)
		if !ok || s.Name != c.size || len(r.labels) != s.Agents() || r.turns != s.Turns() {
			t.Errorf("%v: %d agents, %d turns; the question says %v", c.args, len(r.labels), r.turns, s)
		}
		if !strings.Contains(r.prompts["angles"], "\nwhy?\n") {
			t.Errorf("%v: asked %s", c.args, r.prompts["angles"])
		}
	}
	for args, want := range map[string]string{"": "needs a question", "--size small": "needs a question", "--size huge why?": "normal or small, not huge"} {
		if got := (&researcher{}).research(t, args); !strings.Contains(got, want) {
			t.Errorf("%q: %s", args, got)
		}
	}
	if _, ok := (saved.Workflow{Meta: w.Meta}).Research(nil); ok {
		t.Error("the person's own workflow of that name has no such sizes")
	}
}

// Whatever fails, the run ends with what there is.
func TestDeepResearchEndsWithWords(t *testing.T) {
	for upTo, want := range map[string]string{"angles": "no search found a source", "history": "none of the pages could be read", "Go version 1 is released": "could be confirmed"} {
		on := true
		r := &researcher{answer: func(c script.Call) any {
			if !on {
				return nil
			}
			on = c.Label != upTo
			return goHistory(c)
		}}
		if got := r.research(t, when); !strings.Contains(got, want) || upTo != "angles" && !strings.Contains(got, go1) {
			t.Errorf("after %s: %s", upTo, got)
		}
	}
}
