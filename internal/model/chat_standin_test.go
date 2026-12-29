package model_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Chat Completions as the stand-in has them, with each provider's own ways.

func field(m map[string]any, name string) string { s, _ := m[name].(string); return s }

// refuseChat is what the services refuse of a chat's messages.
func (p *standIn) refuseChat(body map[string]any) string {
	open := map[string]bool{}
	off := strings.Contains(fmt.Sprint(body["thinking"]), "disabled") // then nothing has to come back
	for _, v := range list(body["messages"]) {
		m := v.(map[string]any)
		for _, f := range []string{"reasoning", "reasoning_content", "reasoning_details"} {
			if m[f] != nil && f != p.s.thinks {
				return "messages: " + f + " is not a field"
			}
		}
		if len(open) > 0 && m["role"] != "tool" {
			return fmt.Sprint("no result for ", open)
		}
		if m["role"] == "tool" {
			id := field(m, "tool_call_id")
			if _, ok := m["content"].(string); !ok && list(m["content"]) == nil || !open[id] {
				return "a result without its call or its text: " + id
			}
			delete(open, id)
			continue
		}
		calls := list(m["tool_calls"])
		for i, c := range calls {
			c := c.(map[string]any)
			id, f := field(c, "id"), c["function"].(map[string]any)
			if a := field(f, "arguments"); !json.Valid([]byte(a)) || a[0] != '{' {
				return "arguments: " + a
			}
			if open[id] = true; !p.s.back || off || i > 0 || !strings.HasPrefix(id, p.s.callID+"own") && p.s.thinks != "signature" {
				continue
			}
			raw, _ := json.Marshal(m["content"])
			if p.s.thinks == "signature" {
				raw, _ = json.Marshal(c["extra_content"])
			} else if p.s.thinks != "parts" {
				raw, _ = json.Marshal(m[p.s.thinks])
			}
			want := map[string]string{
				"reasoning": `"because so"`, "reasoning_content": `"because so"`, "signature": `thought_signature`,
				"parts":             `[{"closed":true,"thinking":[{"text":"because so","type":"text"}],"type":"thinking"},{"text":"Two calls.","type":"text"}]`,
				"reasoning_details": `[{"format":"f1","id":"r1","index":0,"signature":"SIG","text":"because so","type":"reasoning.text"},{"data":"ENC","format":"f1","id":"r2","index":1,"type":"reasoning.encrypted"}]`,
			}[p.s.thinks]
			if !strings.Contains(string(raw), want) {
				return fmt.Sprintf("the thinking of %s is missing: %s", id, raw)
			}
		}
	}
	return ""
}

// chat is an answer in Chat Completions.
func (p *standIn) chat(scene string, stream bool) string {
	type m = map[string]any
	var b strings.Builder
	finish, message := "stop", m{"role": "assistant"}
	send := func(delta m, finish any) {
		if stream {
			raw, _ := json.Marshal(m{"model": "some-model", "choices": []m{{"index": 0, "delta": delta, "finish_reason": finish}}})
			fmt.Fprintf(&b, "data: %s\n\n", raw)
		}
	}
	if stream {
		b.WriteString(": a comment to keep the line open\n\n")
	}
	think := func() {
		switch p.s.thinks {
		case "reasoning", "reasoning_content":
			send(m{p.s.thinks: "because"}, nil)
			send(m{p.s.thinks: " so"}, nil)
			message[p.s.thinks] = "because so"
		case "parts":
			for _, w := range []string{"because", " so"} {
				send(m{"content": []m{{"type": "thinking", "thinking": []m{{"type": "text", "text": w}}, "closed": w == " so"}}}, nil)
			}
			message["content"] = []m{{"type": "thinking", "thinking": []m{{"type": "text", "text": "because so"}}, "closed": true}}
		case "reasoning_details":
			d := func(more m) []m {
				out := m{"type": "reasoning.text", "id": "r1", "format": "f1", "index": 0}
				for k, v := range more {
					out[k] = v
				}
				return []m{out}
			}
			sealed := m{"type": "reasoning.encrypted", "id": "r2", "format": "f1", "index": 1, "data": "ENC"}
			send(m{"reasoning": "because", "reasoning_details": d(m{"text": "because"})}, nil)
			send(m{"reasoning": " so", "reasoning_details": d(m{"text": " so"})}, nil)
			send(m{"reasoning_details": d(m{"signature": "SIG"})}, nil)
			send(m{"reasoning_details": []m{sealed}}, nil)
			message["reasoning"], message["reasoning_details"] = "because so", append(d(m{"text": "because so", "signature": "SIG"}), sealed)
		}
	}
	say := func(words ...string) {
		for _, w := range words {
			send(m{"content": w}, nil)
		}
		text := strings.Join(words, "")
		if parts, ok := message["content"].([]m); ok {
			message["content"] = append(parts, m{"type": "text", "text": text})
		} else {
			message["content"] = text
		}
	}
	switch scene {
	case "calls":
		think()
		say("Two", " calls.")
		var calls []m
		for i, args := range []string{`{"command":"ls"}`, ``} {
			id, extra := fmt.Sprint(p.s.callID, "own", i), any(nil)
			if p.s.thinks == "parts" {
				id = fmt.Sprint("own", i, "Ab3x") + "Z"
				id = id[:9]
			}
			index := i
			if p.s.thinks == "signature" {
				if index = 0; i == 0 {
					extra = m{"google": m{"thought_signature": "SIG"}}
				}
			}
			call := func(args string) m {
				out := m{"index": index, "id": id, "type": "function", "function": m{"name": "bash", "arguments": args}}
				if extra != nil {
					out["extra_content"] = extra
				}
				return out
			}
			calls = append(calls, call(args))
			if p.s.whole || args == "" {
				send(m{"tool_calls": []m{call(args)}}, nil)
				continue
			}
			send(m{"tool_calls": []m{call("")}}, nil)
			for _, piece := range []string{args[:5], args[5:]} {
				send(m{"tool_calls": []m{{"index": index, "function": m{"arguments": piece}}}}, nil)
			}
		}
		message["tool_calls"], finish = calls, "tool_calls"
	case "cut":
		say("Hel", "lo")
		if finish = "length"; p.s.cut != "" {
			finish = p.s.cut
		}
	case "refusal":
		say("I will not.")
		finish = "content_filter"
	case "midway":
		if p.asked == 1 && stream {
			say("Hel")
			b.WriteString("data: " + p.s.midway + "\n\n")
			return b.String()
		}
		say("Hel", "lo")
	default:
		say("Hel", "lo")
	}
	usage := m{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}
	switch p.s.cached {
	case "top":
		usage["cached_tokens"] = 60
	case "hit":
		usage["prompt_cache_hit_tokens"], usage["prompt_cache_miss_tokens"] = 60, 40
	default:
		usage["prompt_tokens_details"] = m{"cached_tokens": 60}
	}
	if !stream {
		raw, _ := json.Marshal(m{"id": "1", "object": "chat.completion", "model": "some-model", "usage": usage, "choices": []m{{"index": 0, "message": message, "finish_reason": finish}}})
		return string(raw)
	}
	send(m{}, finish)
	raw, _ := json.Marshal(m{"model": "some-model", "choices": []m{}, "usage": usage})
	fmt.Fprintf(&b, "data: %s\n\ndata: [DONE]\n\n", raw)
	return b.String()
}

var nine = regexp.MustCompile(`^[a-zA-Z0-9]{9}$`)

// noMax refuses the output limit's newer name where the documentation has
// only the older one, and names in results where it says so.
func refuses(newMax, name, ids bool) func(map[string]any) string {
	return func(body map[string]any) string {
		if newMax && body["max_completion_tokens"] != nil || body["max_completion_tokens"] == nil && body["max_tokens"] == nil {
			return "max_completion_tokens is not a field"
		}
		for _, v := range list(body["messages"]) {
			m := v.(map[string]any)
			if name && m["name"] != nil {
				return "messages: name is not supported"
			}
			for _, c := range append(list(m["tool_calls"]), map[string]any{"id": m["tool_call_id"]}) {
				if id := field(c.(map[string]any), "id"); ids && id != "" && !nine.MatchString(id) {
					return "Tool call id was " + id + " but must be a-z, A-Z, 0-9, with a length of 9."
				}
			}
		}
		return ""
	}
}
