package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func fakeStream(events ...*core.Event) *client.EventStream {
	s := &client.EventStream{Events: make(chan *core.Event, len(events)), Errs: make(chan error), Done: make(chan struct{})}
	for _, ev := range events {
		s.Events <- ev
	}
	close(s.Events)
	return s
}

func jsonLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var objs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		objs = append(objs, m)
	}
	return objs
}

func TestPrintJSONStream(t *testing.T) {
	var buf bytes.Buffer
	opts := Options{Out: &buf, OutputFormat: "stream-json", Model: "m"}
	err := printJSON(context.Background(), &opts, "tsk_1", fakeStream(
		&core.Event{Type: "tool.start", SessionID: "ses_1", Data: map[string]any{"tool_call_id": "c1", "tool": "bash", "arguments": `{"command":"ls"}`}},
		&core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "summary": "2 files"}},
		&core.Event{Type: "model.delta", Data: map[string]any{"text": "Two ", "turn": 2.0}},
		&core.Event{Type: "model.delta", Data: map[string]any{"text": "files.", "turn": 2.0}},
		&core.Event{Type: "task.completed", Data: map[string]any{"output": "Two files.", "turn": 2.0, "input_tokens": 7.0, "output_tokens": 3.0, "cost_usd": 0.5}},
	))
	if err != nil {
		t.Fatal(err)
	}
	objs := jsonLines(t, buf.String())
	var kinds []string
	for _, o := range objs {
		kinds = append(kinds, o["type"].(string))
	}
	if got := strings.Join(kinds, ","); got != "system,assistant,user,assistant,result" {
		t.Fatalf("event order %s:\n%s", got, buf.String())
	}
	if objs[0]["session_id"] != "ses_1" || objs[0]["subtype"] != "init" {
		t.Fatalf("init: %v", objs[0])
	}
	use := objs[1]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if use["type"] != "tool_use" || use["input"].(map[string]any)["command"] != "ls" {
		t.Fatalf("tool_use: %v", use)
	}
	text := objs[3]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if text != "Two files." {
		t.Fatalf("answer text %q (a duplicate or split message?)", text)
	}
	res := objs[4]
	if res["result"] != "Two files." || res["is_error"] != false || res["num_turns"] != 2.0 || res["total_cost_usd"] != 0.5 ||
		res["usage"].(map[string]any)["input_tokens"] != 7.0 {
		t.Fatalf("result: %v", res)
	}
}

func TestPrintJSONResultOnly(t *testing.T) {
	var buf bytes.Buffer
	opts := Options{Out: &buf, OutputFormat: "json"}
	if err := printJSON(context.Background(), &opts, "tsk_1", fakeStream(
		&core.Event{Type: "model.delta", SessionID: "ses_1", Data: map[string]any{"text": "Hi", "turn": 1.0}},
		&core.Event{Type: "task.completed", Data: map[string]any{"output": "Hi", "turn": 1.0}},
	)); err != nil {
		t.Fatal(err)
	}
	objs := jsonLines(t, buf.String())
	if len(objs) != 1 || objs[0]["type"] != "result" || objs[0]["subtype"] != "success" || objs[0]["result"] != "Hi" {
		t.Fatalf("json output: %s", buf.String())
	}
}

func TestPrintJSONFailure(t *testing.T) {
	var buf bytes.Buffer
	opts := Options{Out: &buf, OutputFormat: "json"}
	err := printJSON(context.Background(), &opts, "tsk_1", fakeStream(
		&core.Event{Type: "task.failed", SessionID: "ses_1", Data: map[string]any{"error": "HTTP 429"}},
	))
	if !errors.Is(err, ErrPrintFailed) {
		t.Fatalf("err = %v", err)
	}
	objs := jsonLines(t, buf.String())
	if objs[0]["is_error"] != true || objs[0]["subtype"] != "error_during_execution" || objs[0]["result"] != "HTTP 429" {
		t.Fatalf("failure output: %s", buf.String())
	}
}

func TestStreamedMessage(t *testing.T) {
	for line, want := range map[string]string{
		`{"message":{"content":" hi "}}`: "hi",
		`{"message":{"content":[{"type":"text","text":"a"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}},{"type":"text","text":"b"}]}}`: "a\n[Image #1]\nb",
	} {
		if m := streamedMessage([]byte(line)); m.err != nil || m.text != want {
			t.Errorf("%s: %q, %v", line, m.text, m.err)
		}
	}
	for line, want := range map[string]string{
		`{"message":{"content":[{"type":"image"}]}}`: "image/webp",
		`{"message":{"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"no base64!"}}]}}`: "not base64",
		`{"message":"hi"}`: "a string or a list",
		`{}`:               "a string or a list",
	} {
		if m := streamedMessage([]byte(line)); m.err == nil || !strings.Contains(m.err.Error(), want) {
			t.Errorf("%s: %v", line, m.err)
		}
	}
}

func TestPrintJSONPartialAndReplay(t *testing.T) {
	var buf bytes.Buffer
	opts := Options{Out: &buf, OutputFormat: "stream-json", Model: "m", PartialMessages: true,
		sent: &printMessage{raw: map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "hi"}}}}
	if err := printJSON(context.Background(), &opts, "tsk_1", fakeStream(
		&core.Event{Type: "model.delta", SessionID: "ses_1", Data: map[string]any{"text": "one", "turn": 1.0}},
		&core.Event{Type: "model.delta", Data: map[string]any{"text": " two", "turn": 1.0}},
		&core.Event{Type: "task.completed", Data: map[string]any{"output": "one two", "turn": 1.0}},
	)); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, o := range jsonLines(t, buf.String()) {
		k := o["type"].(string)
		if ev, ok := o["event"].(map[string]any); ok {
			k = ev["type"].(string)
		}
		if o["isReplay"] == true {
			k += "(replay)"
		}
		kinds = append(kinds, k)
	}
	want := "system,user(replay),message_start,content_block_start,content_block_delta,content_block_delta,assistant,content_block_stop,message_stop,result"
	if got := strings.Join(kinds, ","); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
