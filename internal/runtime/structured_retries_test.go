package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// A run fails after MAX_STRUCTURED_OUTPUT_RETRIES results that do not have the
// form, five without it, whether they came as a call or as text.
func TestStructuredOutputAttempts(t *testing.T) {
	wrong := func() *model.Response {
		return toolTurn(model.ToolCall{ID: "c1", Name: "structured_output", Arguments: `{"count":"3"}`})
	}
	text := func() *model.Response { return textTurn("three", model.Usage{InputTokens: 1, OutputTokens: 1}) }
	for _, c := range []struct {
		name, env string
		reply     func() *model.Response
		want      int
		why       string
	}{
		{"unset", "", wrong, 5, "$.count must be an integer"},
		{"two", "2", wrong, 2, "$.count must be an integer"},
		{"text", "3", text, 3, "answered in plain text"},
		{"zero is no number of attempts", "0", wrong, 5, "$.count must be an integer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("MAX_STRUCTURED_OUTPUT_RETRIES", c.env)
			var turns []*model.Response
			for range 8 {
				turns = append(turns, c.reply())
			}
			run := newTestRun(t, turns...)
			run.cfg.Task.Metadata = map[string]string{"json_schema": `{"type":"object","properties":{"count":{"type":"integer"}},"required":["count"]}`}
			_, err := run.engine.Run(context.Background(), run.cfg)
			if err == nil || !strings.Contains(err.Error(), c.why) || !strings.Contains(err.Error(), "MAX_STRUCTURED_OUTPUT_RETRIES") {
				t.Errorf("error %v", err)
			}
			if n := len(run.script.requests); n != c.want {
				t.Errorf("%d requests, want %d", n, c.want)
			}
			if err != nil {
				if why := run.eventOfType("task.failed").Data["reason"]; why != "structured_output_retry_exhausted" {
					t.Errorf("reason %v", why)
				}
			}
		})
	}
}
