package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func readEvents(t *testing.T, events ...string) (*anthropicResponse, error) {
	t.Helper()
	var b strings.Builder
	for _, e := range events {
		b.WriteString("data: " + e + "\n\n")
	}
	return readAnthropicStream(context.Background(), &http.Response{Body: io.NopCloser(strings.NewReader(b.String()))}, &streamState{keepReasoning: true})
}

// llama.cpp adds to a block after it started the next one. It crashed the
// daemon.
func TestAnthropicStreamInterleavedBlocks(t *testing.T) {
	out, err := readEvents(t,
		`{"type":"message_start","message":{"id":"m","role":"assistant"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"let "}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"a"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"me"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"s"}}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"c","name":"f","input":{}}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"x\":"}}`,
		`{"type":"content_block_start","index":3,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"1}"}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"b"}}`,
		`{"type":"content_block_delta","index":3,"delta":{"type":"text_delta","text":"c"}}`,
		`{"type":"message_stop"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out.Content[1].Text != "ab" || string(out.Content[2].Input) != `{"x":1}` || out.Content[3].Text != "c" {
		t.Errorf("content %+v", out.Content)
	}
	var thought struct{ Thinking, Signature string }
	if len(out.blocks) != 4 || json.Unmarshal(out.blocks[0], &thought) != nil || thought.Thinking != "let me" || thought.Signature != "s" {
		t.Errorf("kept %s", out.blocks)
	}
}

func TestAnthropicStreamBadIndex(t *testing.T) {
	for _, index := range []string{"-1", "2000000000"} {
		for _, kind := range []string{"start", "delta"} {
			if _, err := readEvents(t, `{"type":"content_block_`+kind+`","index":`+index+`,"content_block":{"type":"text"},"delta":{"type":"text_delta","text":"x"}}`); err == nil {
				t.Errorf("block %s of %s accepted", index, kind)
			}
		}
	}
}
