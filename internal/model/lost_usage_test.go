package model

import (
	"context"
	"fmt"
	"testing"
)

// Card #470: what the provider named of an answer that broke off is reported
// each time, and what the whole answer used is not reported besides.
func TestLostUsage(t *testing.T) {
	const start = `data: {"type":"message_start","message":{"id":"m1","role":"assistant","usage":{"input_tokens":3,"output_tokens":1,"cache_read_input_tokens":40,"cache_creation_input_tokens":5}}}

`
	const end = `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":9}}

`
	const chunk = `data: {"choices":[{"index":0,"delta":{"content":"hello"}}],"usage":{"prompt_tokens":10,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":4}}}

`
	for _, c := range []struct {
		name   string
		wire   Wire
		bodies []string
		want   string
	}{
		{"broken twice, then whole", WireAnthropic, []string{start + "RESET", start, start + end}, "[{3 1 40 5 0 0} {3 1 40 5 0 0}] {3 9 40 5 0 0}"},
		{"nothing named", WireAnthropic, []string{"RESET", start + end}, "[] {3 9 40 5 0 0}"},
		{"an error in the stream", WireAnthropic, []string{start + "data: {\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"no\"}}\n\n"}, "[{3 1 40 5 0 0}] {0 0 0 0 0 0}"},
		{"openai", WireOpenAI, []string{chunk + "RESET", chunk + openAIFinished}, "[{6 2 4 0 0 0}] {6 2 4 0 0 0}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, _ := breakingProvider(t, c.wire, c.bodies...)
			lost := []Usage{}
			resp, err := p.CompleteStream(WithLostUsage(context.Background(), func(u Usage) { lost = append(lost, u) }),
				Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, StreamHandler{Text: func(string) {}})
			if resp == nil {
				resp = &Response{}
			}
			if got := fmt.Sprint(lost, " ", resp.Usage); got != c.want {
				t.Errorf("%s, want %s (%v)", got, c.want, err)
			}
		})
	}
}
