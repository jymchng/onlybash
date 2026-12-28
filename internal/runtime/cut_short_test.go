package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// An answer that the output limit or the provider's filter ended is no
// result: the turn fails, says what to do, and keeps the text.
func TestAnswerCutShort(t *testing.T) {
	t.Parallel()
	reply := func(stop, text string) *model.Response {
		r := textTurn(text, model.Usage{InputTokens: 100, OutputTokens: 20})
		r.StopReason = stop
		return r
	}
	for _, c := range []struct{ stop, text, says string }{
		{model.StopMaxTokens, "The first half", "Send “continue” for the rest"},
		{model.StopMaxTokens, "", "reached the output limit"},
		{model.StopFilter, "The first half", "content filter stopped the answer"},
		{model.StopFilter, " \n", "content filter stopped the answer"},
		{model.StopRefusal, "", "declined to answer"},
	} {
		run := newTestRun(t, reply(c.stop, c.text))
		_, err := run.engine.Run(context.Background(), run.cfg)
		if err == nil || !strings.Contains(err.Error(), c.says) || c.text == "" && strings.Contains(err.Error(), "continue") {
			t.Errorf("%s %q: %v", c.stop, c.text, err)
		}
		var end *core.Event
		for i := range run.events {
			switch run.events[i].Type {
			case "task.failed":
				end = &run.events[i]
			case "task.completed":
				t.Errorf("%s %q: completed", c.stop, c.text)
			}
		}
		if end == nil || strings.TrimSpace(c.text) != "" && end.Data["partial_output"] != c.text {
			t.Errorf("%s %q: %+v", c.stop, c.text, end)
		}
		tr := runtime.NewTranscript(run.cfg.TranscriptPath)
		if err := tr.Load(); err != nil {
			t.Fatal(err)
		}
		last := tr.Entries()[len(tr.Entries())-1]
		if kept := last.Role == model.RoleAssistant; kept != (strings.TrimSpace(c.text) != "") || kept && last.Notice == "" {
			t.Errorf("%s %q: the conversation ends with %+v", c.stop, c.text, last)
		}
	}

	// A subagent's parent gets the text, with a word on it.
	run := newTestRun(t, reply(model.StopMaxTokens, "Three of the files"))
	run.cfg.Task.ParentTaskID = "tsk_parent"
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || !strings.HasPrefix(res.Output, "Three of the files\n\n[The answer reached the output limit") || !strings.HasSuffix(res.Output, "may be incomplete.]") {
		t.Errorf("%+v %v", res, err)
	}
	for _, stop := range []string{"end_turn", "stop_sequence", "", "pause_turn"} {
		run := newTestRun(t, reply(stop, "All of it"))
		if res, err := run.engine.Run(context.Background(), run.cfg); err != nil || res.Output != "All of it" {
			t.Errorf("%q: %+v %v", stop, res, err)
		}
	}
}
