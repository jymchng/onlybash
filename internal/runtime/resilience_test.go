package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// down is a server's own failure, as the clients report it when their
// retries have run out.
var down = fmt.Errorf("gw has a problem of its own (HTTP 503): %w", model.ErrUnavailable)

// scripted answers each model call by the model's name, and counts them.
type scripted struct {
	seen  []string
	reply func(n int, req model.Request) (*model.Response, error)
}

func (s *scripted) Name() string { return "scripted" }

func (s *scripted) Complete(_ context.Context, req model.Request) (*model.Response, error) {
	what := req.Model
	if isText(req) {
		what += " compacts"
	}
	s.seen = append(s.seen, what)
	return s.reply(len(s.seen), req)
}

func resilient(t *testing.T, chain string, reply func(n int, req model.Request) (*model.Response, error)) (*testRun, *scripted) {
	t.Helper()
	run := newTestRun(t)
	p := &scripted{reply: reply}
	run.cfg.Provider = p
	run.cfg.Agent.Model = "big"
	run.cfg.Prompt = strings.Repeat("do the thing ", 200) // more than its summary
	run.cfg.FallbackModels = strings.Fields(chain)
	return run, p
}

// A model that is not available is replaced, and a run stays on the one that
// answered. A rate limit replaces none (card #414).
func TestFallbackChain(t *testing.T) {
	t.Parallel()
	note := call("c1", "transcript", map[string]any{"action": "append", "content": "note"})
	for name, c := range map[string]struct {
		err  error // of big
		want string
		fail string
	}{
		"server error":    {down, "big,medium,small,small", ""},
		"rate limit":      {fmt.Errorf("HTTP 429: %w", model.ErrRateLimited), "big", "HTTP 429"},
		"overloaded":      {fmt.Errorf("overloaded_error: %w (%w)", model.ErrRateLimited, model.ErrUnavailable), "big,medium,small,small", ""},
		"invalid request": {fmt.Errorf("bad tool schema: %w", model.ErrInvalidRequest), "big", "bad tool schema"},
		"no connection":   {errors.New("no connection to gw"), "big", "no connection"},
	} {
		turns := 0
		run, p := resilient(t, "big medium small", func(_ int, req model.Request) (*model.Response, error) {
			switch req.Model {
			case "big":
				return nil, c.err
			case "medium":
				return nil, fmt.Errorf("no such model: %w", model.ErrInvalidRequest)
			}
			if turns++; turns == 1 {
				return toolTurn(note), nil
			}
			return textTurn("done", model.Usage{}), nil
		})
		res, err := run.engine.Run(context.Background(), run.cfg)
		if got := strings.Join(p.seen, ","); got != c.want {
			t.Errorf("%s: asked %s, want %s", name, got, c.want)
		}
		if c.fail != "" {
			if err == nil || !strings.Contains(err.Error(), c.fail) || run.hasEvent("model.fallback") {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err != nil || res.Output != "done" {
			t.Errorf("%s: %v %+v", name, err, res)
		}
		if run.cfg.Agent.Model != "big" {
			t.Error("the agent itself was changed")
		}
		// Shown again when the conversation is opened again: once.
		tr := runtime.NewTranscript(run.cfg.TranscriptPath)
		if err := tr.Load(); err != nil {
			t.Fatal(err)
		}
		var notices []string
		for _, e := range tr.Entries() {
			if e.Notice != "" {
				notices = append(notices, e.Notice)
			}
		}
		if len(notices) != 1 || notices[0] != core.SwitchedModel("big", "small") {
			t.Errorf("%s: notices %q", name, notices)
		}
	}
}

// When all fail the run ends, each asked once, and says what was tried.
func TestFallbackAllFail(t *testing.T) {
	t.Parallel()
	run, p := resilient(t, "medium small", func(_ int, req model.Request) (*model.Response, error) {
		if req.Model == "small" {
			return nil, fmt.Errorf("small is busy: %w", model.ErrRateLimited)
		}
		return nil, down
	})
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.StopFailure: says(hooks.Outcome{})}}
	run.cfg.Hooks = h
	_, err := run.engine.Run(context.Background(), run.cfg)
	if len(h.reqs) != 1 || h.reqs[0].Kind != "server_error" { // the first one's, not the last one's
		t.Errorf("StopFailure: %+v", h.reqs)
	}
	if len(p.seen) != 3 || err == nil || !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("%v after %v", err, p.seen)
	}
	for _, want := range []string{"gw has a problem of its own (HTTP 503)", "medium", "small is busy"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is not in: %v", want, err)
		}
	}
}

// A fallback model whose rate is limited is not left for the next one.
func TestFallbackStopsAtARateLimit(t *testing.T) {
	t.Parallel()
	run, p := resilient(t, "medium small", func(_ int, req model.Request) (*model.Response, error) {
		if req.Model == "medium" {
			return nil, fmt.Errorf("medium is busy: %w", model.ErrRateLimited)
		}
		return nil, down
	})
	_, err := run.engine.Run(context.Background(), run.cfg)
	if got := strings.Join(p.seen, ","); got != "big,medium" || err == nil || !strings.Contains(err.Error(), "medium is busy") {
		t.Fatalf("%v after %s", err, got)
	}
}

func tooLong(says string) error { return fmt.Errorf("%w: %s", model.ErrContextOverflow, says) }

func TestOverflow(t *testing.T) {
	t.Parallel()
	summary := func() (*model.Response, error) { return textTurn(summaryReply, model.Usage{}), nil }
	limit := "the input token count (300000) exceeds the maximum number of tokens allowed (262144)"
	for name, c := range map[string]struct {
		chain string
		reply func(n int, req model.Request) (*model.Response, error)
		seen  string
		fails []string // in the error
	}{
		// What the provider says need not have words that are known here.
		"once": {"", func(n int, req model.Request) (*model.Response, error) {
			if n == 1 {
				return nil, tooLong(limit)
			}
			if isText(req) {
				return summary()
			}
			return textTurn("done", model.Usage{}), nil
		}, "big,big compacts,big", nil},
		"twice": {"small", func(_ int, req model.Request) (*model.Response, error) {
			if isText(req) {
				return summary()
			}
			return nil, tooLong(limit)
		}, "big,big compacts,big", []string{"262144", "summarised", "/clear"}},
		"no summary": {"small", func(_ int, req model.Request) (*model.Response, error) {
			if isText(req) {
				return nil, errors.New("the summary broke")
			}
			return nil, tooLong(limit)
		}, "big,big compacts", []string{"262144", "the summary broke"}},
		// The request for the summary holds the conversation, too.
		"the summary's request is too long": {"", func(n int, req model.Request) (*model.Response, error) {
			if n < 3 {
				return nil, tooLong(limit)
			}
			if isText(req) {
				return summary()
			}
			return textTurn("done", model.Usage{}), nil
		}, "big,big compacts,big compacts,big", nil},
		"on the fallback model": {"small", func(n int, req model.Request) (*model.Response, error) {
			switch {
			case req.Model == "big":
				return nil, down
			case n == 2:
				return nil, tooLong(limit)
			case isText(req):
				return summary()
			}
			return textTurn("done", model.Usage{}), nil
		}, "big,small,small compacts,small", nil},
		"a rate limit in tokens": {"", func(int, model.Request) (*model.Response, error) {
			return nil, fmt.Errorf("too many tokens, please wait: %w", model.ErrRateLimited)
		}, "big", []string{"please wait"}},
	} {
		run, p := resilient(t, c.chain, c.reply)
		res, err := run.engine.Run(context.Background(), run.cfg)
		if got := strings.Join(p.seen, ","); got != c.seen {
			t.Errorf("%s: asked %s, want %s (%v)", name, got, c.seen, err)
		}
		if len(c.fails) == 0 && (err != nil || res.Output != "done") {
			t.Errorf("%s: %v", name, err)
		}
		for _, want := range c.fails {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q is not in: %v", name, want, err)
			}
		}
	}
}

// A silent provider is not the end of the run's own time, and the advice is
// said once however many models were silent.
func TestFallbackAdviceIsSaidOnce(t *testing.T) {
	t.Parallel()
	run, _ := resilient(t, "medium", func(int, model.Request) (*model.Response, error) {
		return nil, &model.Problem{What: "The provider sent nothing for 5m", Do: "Check the network."}
	})
	_, err := run.engine.Run(context.Background(), run.cfg)
	if err == nil || strings.Count(err.Error(), "Check the network") != 1 {
		t.Fatal(err)
	}
}

// Each model is told whether another one can take over (card #464).
func TestFallbackLeftIsSaid(t *testing.T) {
	t.Parallel()
	var got []string
	run, _ := resilient(t, "big medium big small", func(_ int, req model.Request) (*model.Response, error) {
		got = append(got, fmt.Sprintf("%s %v", req.Model, req.HasFallback))
		return nil, down
	})
	_, _ = run.engine.Run(context.Background(), run.cfg)
	if s := strings.Join(got, ", "); !strings.HasPrefix(s, "big true, medium true, ") || !strings.HasSuffix(s, "small false") {
		t.Fatal(s)
	}
}
