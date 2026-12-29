package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// piecesProvider streams its pieces, a second between two; "RESTART" breaks the
// stream off and begins again.
type piecesProvider struct {
	pieces []string
	err    error
}

func (piecesProvider) Name() string { return "pieces" }
func (p piecesProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	return p.CompleteStream(ctx, req, model.StreamHandler{})
}

func (p piecesProvider) CompleteStream(_ context.Context, _ model.Request, h model.StreamHandler) (*model.Response, error) {
	text := ""
	for _, s := range p.pieces {
		if s == "RESTART" {
			h.Restart()
			text = ""
			continue
		}
		h.Text(s)
		text += s
		time.Sleep(time.Second)
	}
	return textTurn(text, model.Usage{}), p.err
}

// Card #512: the lines of an answer go through the MessageDisplay hooks while
// it streams, the person sees what those make of it, and the output is the
// text itself. With -p there is one call.
func TestMessageDisplay(t *testing.T) {
	upper := func(req hooks.Request) hooks.Outcome {
		s := strings.ToUpper(req.More["delta"].(string))
		return hooks.Outcome{Display: &s}
	}
	slow := func(req hooks.Request) hooks.Outcome {
		time.Sleep(2500 * time.Millisecond)
		return upper(req)
	}
	lines := []string{"one\ntw", "o\nthree\n", "four"}
	for name, c := range map[string]struct {
		pieces []string
		hook   func(hooks.Request) hooks.Outcome
		print  bool
		err    error
		calls  string // the deltas; ! is the final one
		shown  string // the events, | between
		output string
	}{
		"no hook":        {pieces: lines, shown: "one\ntw|o\nthree\n|four", output: "one\ntwo\nthree\nfour"},
		"lines":          {pieces: lines, hook: upper, calls: "one\n|two\nthree\n|four!", shown: "ONE\n|TWO\nTHREE\n|FOUR", output: "one\ntwo\nthree\nfour"},
		"slow hook":      {pieces: []string{"one\n", "two\n", "three\n", "four"}, hook: slow, calls: "one\n|two\nthree\n|four!", shown: "ONE\n|TWO\nTHREE\n|FOUR", output: "one\ntwo\nthree\nfour"},
		"ends a line":    {pieces: []string{"one\n"}, hook: upper, calls: "one\n|!", shown: "ONE\n", output: "one\n"},
		"no answer":      {pieces: lines, hook: says(hooks.Outcome{}), calls: "one\n|two\nthree\n|four!", shown: "one\n|two\nthree\n|four", output: "one\ntwo\nthree\nfour"},
		"with -p":        {pieces: lines, hook: upper, print: true, calls: "one\ntwo\nthree\nfour!", shown: "ONE\nTWO\nTHREE\nFOUR", output: "one\ntwo\nthree\nfour"},
		"starts again":   {pieces: []string{"one\nx", "RESTART", "two\ny"}, hook: upper, calls: "one\n|two\n|y!", shown: "ONE\n|RESTART|TWO\n|Y", output: "two\ny"},
		"broke off":      {pieces: []string{"one\nx"}, err: errors.New("gone"), hook: upper, calls: "one\n|x!", shown: "ONE\n|X"},
		"nothing to say": {pieces: []string{"\n"}, hook: upper},
	} {
		t.Run(name, func(t *testing.T) {
			tr := newTestRun(t)
			tr.cfg.Provider = piecesProvider{c.pieces, c.err}
			tr.cfg.DefaultTimeout = time.Hour
			if !c.print {
				tr.cfg.Task.Metadata = map[string]string{"interactive": "true"}
			}
			h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{}}
			if c.hook != nil {
				h.on[hooks.MessageDisplay] = c.hook
			}
			tr.cfg.Hooks = h
			synctest.Test(t, func(t *testing.T) {
				res, err := tr.engine.Run(context.Background(), tr.cfg)
				if c.err == nil && (err != nil || strings.TrimSpace(res.Output) != strings.TrimSpace(c.output)) {
					t.Errorf("output %+v %v", res, err)
				}
				synctest.Wait()
			})
			var calls, ids []string
			index := 0
			for _, req := range h.reqs {
				if req.Event != hooks.MessageDisplay {
					continue
				}
				id := req.More["message_id"].(string)
				if !slices.Contains(ids, id) {
					ids, index = append(ids, id), 0
				}
				if req.More["index"] != index || len(id) != 36 || len(req.More["turn_id"].(string)) != 36 {
					t.Errorf("call %d: %v", index, req.More)
				}
				index++
				s := req.More["delta"].(string)
				if req.More["final"] == true {
					s += "!"
				}
				calls = append(calls, s)
			}
			if got := strings.Join(calls, "|"); got != c.calls {
				t.Errorf("the hook got %q, want %q", got, c.calls)
			}
			var shown []string
			for _, ev := range tr.events {
				switch ev.Type {
				case "model.restart":
					shown = append(shown, "RESTART")
				case "model.delta":
					s, _ := ev.Data["text"].(string)
					if d, ok := ev.Data["display"].(string); ok {
						s = d
					}
					shown = append(shown, s)
				case "hook.started", "hook.finished":
					t.Errorf("the conversation tells of the hook: %v", ev)
				}
			}
			if got := strings.Join(shown, "|"); got != c.shown && name != "nothing to say" {
				t.Errorf("shown %q, want %q", got, c.shown)
			}
			if c.output != "" {
				tr2 := runtime.NewTranscript(tr.cfg.TranscriptPath)
				if err := tr2.Load(); err != nil {
					t.Fatal(err)
				}
				es := tr2.Entries()
				if got := es[len(es)-1].Content; strings.TrimSpace(got) != strings.TrimSpace(c.output) {
					t.Errorf("the transcript has %q", got)
				}
			}
		})
	}
}

// A turn that is stopped waits for no hook: the text is shown as it is.
func TestMessageDisplayWhenStopped(t *testing.T) {
	tr := newTestRun(t)
	tr.cfg.Task.Metadata = map[string]string{"interactive": "true"}
	ctx, stop := context.WithCancel(context.Background())
	tr.cfg.Provider = piecesProvider{[]string{"one\n"}, nil}
	tr.cfg.Hooks = stoppedHooks{stop}
	start := time.Now()
	_, _ = tr.engine.Run(ctx, tr.cfg)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("it took %s", d)
	}
	if got, _ := tr.deltaText(); got != "one\n" {
		t.Errorf("shown %q", got)
	}
}

// stoppedHooks stops the turn and then waits for the end of its context, as a
// program does that is killed with it.
type stoppedHooks struct{ stop func() }

func (stoppedHooks) Matches(event, _ string, _ json.RawMessage) bool {
	return event == hooks.MessageDisplay
}
func (h stoppedHooks) Run(ctx context.Context, _ hooks.Request, _ hooks.Emit) hooks.Outcome {
	h.stop()
	<-ctx.Done()
	return hooks.Outcome{Decision: hooks.Block}
}
