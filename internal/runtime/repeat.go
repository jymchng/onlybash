package runtime

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/model"
)

// Repeated calls (PRD-056). With Config.RepeatNotice set, the result of the
// Nth identical call in a row says so, and tool.repeated tells clients. It
// states the fact and nothing else: what to do about it is the model's
// choice.

// repeatCounter counts identical calls in a row.
type repeatCounter struct {
	key   string
	count int
}

func (r *repeatCounter) reset() { *r = repeatCounter{} }

// next counts a call. Polling tools neither count nor reset: asking the same
// question again is what they are for. It returns 0 for them.
func (r *repeatCounter) next(call model.ToolCall) int {
	if call.Name == "shell_output" || call.Name == "session_status" {
		return 0
	}
	key := call.Name + "\x00" + canonicalArguments(call.Arguments)
	if key != r.key {
		r.key, r.count = key, 0
	}
	r.count++
	return r.count
}

// canonicalArguments is args with sorted keys and no spacing, or args itself
// when it is not JSON.
func canonicalArguments(args string) string {
	if strings.TrimSpace(args) == "" {
		return "{}"
	}
	if !json.Valid([]byte(args)) {
		return args
	}
	dec := json.NewDecoder(strings.NewReader(args))
	dec.UseNumber() // large ids must stay different
	var v any
	if dec.Decode(&v) != nil {
		return args
	}
	out, err := json.Marshal(v)
	if err != nil {
		return args
	}
	return string(out)
}

// replyFacts is what runToolCall needs to know about the reply its calls came
// from. It is fixed before the first call starts, so calls that run side by
// side see the same values in any order.
type replyFacts struct {
	// cutOff says the output limit ended the reply.
	cutOff bool
	// repeats are the counts to report, by tool call id.
	repeats map[string]int
	// brought are the instruction files that its calls have added so far.
	brought map[string]bool
}

// readReply collects the facts of a reply, in call order.
func (st *runState) readReply(resp *model.Response) replyFacts {
	f := replyFacts{cutOff: resp.StopReason == model.StopMaxTokens}
	if len(st.cfg.RepeatNotice) == 0 {
		return f
	}
	for _, c := range resp.Message.ToolCalls {
		n := st.repeat.next(c)
		for _, at := range st.cfg.RepeatNotice {
			if n > 0 && n == at {
				if f.repeats == nil {
					f.repeats = map[string]int{}
				}
				f.repeats[c.ID] = n
			}
		}
	}
	return f
}

func withRepeatNotice(payload string, count int) string {
	return withField(payload, "repeat_notice", fmt.Sprintf("identical call %d in a row", count))
}

// withField adds a text to a result, which is a JSON object. It is added
// after the output cap, so a long result does not lose it.
func withField(payload, key, text string) string {
	body := strings.TrimSuffix(payload, "}")
	if body == payload {
		return payload
	}
	if body != "{" {
		body += ","
	}
	value, err := json.Marshal(text)
	if err != nil {
		return payload
	}
	return fmt.Sprintf(`%s%q:%s}`, body, key, value)
}
