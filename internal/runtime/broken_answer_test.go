package runtime_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// brokenProvider breaks off each time: the first try says the most.
type brokenProvider struct{ tries []string }

func (brokenProvider) Name() string { return "broken" }
func (p brokenProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	return p.CompleteStream(ctx, req, model.StreamHandler{})
}
func (p brokenProvider) CompleteStream(_ context.Context, _ model.Request, h model.StreamHandler) (*model.Response, error) {
	for i, text := range p.tries {
		if i > 0 {
			h.Restart()
		}
		h.Text(text)
	}
	return nil, errors.New("the connection is gone")
}

// Card #459: what came of an answer that no try brought to its end stays on
// the screen, in the conversation and in the turn's last event.
func TestBrokenAnswerIsKept(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a paragraph that is whole ", 8)
	for name, tries := range map[string][]string{
		"the last try says less": {long, "a par"},
		"the last says nothing":  {long, ""},
		"the last says the most": {"a par", long},
	} {
		run := newTestRun(t)
		run.cfg.Provider = brokenProvider{tries}
		if _, err := run.engine.Run(context.Background(), run.cfg); err == nil {
			t.Fatal("no error")
		}
		if got, _ := run.deltaText(); got != long {
			t.Errorf("%s: the screen has %q", name, got)
		}
		tr := runtime.NewTranscript(run.cfg.TranscriptPath)
		if err := tr.Load(); err != nil {
			t.Fatal(err)
		}
		entries := tr.Entries()
		if last := entries[len(entries)-1]; last.Role != model.RoleAssistant || last.Content != long || !strings.Contains(last.Notice, "broke off") {
			t.Errorf("%s: the conversation ends with %+v", name, last)
		}
		var end *core.Event
		for i := range run.events {
			if run.events[i].Type == "task.failed" {
				end = &run.events[i]
			}
		}
		if end == nil || end.Data["partial_output"] != long || !strings.Contains(end.Data["error"].(string), "send “continue”") {
			t.Errorf("%s: the last event is %+v", name, end)
		}
	}
}
