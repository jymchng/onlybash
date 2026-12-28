package model

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// PRD-007: parse a 500-delta Messages API stream into text deltas (no
// network).
func BenchmarkAnthropicStreamParse(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`data: {"type":"message_start","message":{"id":"m","model":"x","role":"assistant","usage":{"input_tokens":3}}}` + "\n\n")
	sb.WriteString(`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&sb, `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"word%d "}}`+"\n\n", i)
	}
	sb.WriteString(`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":500}}` + "\n\n")
	sb.WriteString(`data: {"type":"message_stop"}` + "\n\n")
	body := sb.String()
	n := 0
	st := &streamState{h: StreamHandler{Text: func(string) { n++ }}}
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := readAnthropicStream(context.Background(), &http.Response{Body: io.NopCloser(strings.NewReader(body))}, st); err != nil {
			b.Fatal(err)
		}
	}
}
