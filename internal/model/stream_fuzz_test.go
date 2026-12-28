package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// inPieces hands out at most n bytes at a time.
type inPieces struct {
	r io.Reader
	n int
}

func (p inPieces) Read(b []byte) (int, error) { return p.r.Read(b[:min(len(b), p.n)]) }

// FuzzProviderStream (card #480): a stream of any provider is read or
// refused, never a crash, and however the network cuts it the answer and the
// text shown are the same.
func FuzzProviderStream(f *testing.F) {
	f.Add([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hé\",\"tool_calls\":[{\"index\":0,\"id\":\"a\",\"function\":{\"name\":\"bash\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":1}}\r\n\r\ndata: [DONE]\n\n"), uint8(3))
	f.Add([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"usage\":{\"input_tokens\":1}}}\n\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\ndata: {\"type\":\"message_stop\"}\n\n"), uint8(5))
	f.Add([]byte("data: {\"type\":\"content_block_delta\",\"index\":-1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\"}}\n\n"), uint8(1))
	f.Add([]byte("data: {\"type\":\"content_block_start\",\"index\":999999999,\"content_block\":{\"type\":\"thinking\"}}\n\n"), uint8(1))
	f.Add([]byte("data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"i\",\"call_id\":\"c\",\"name\":\"bash\"}}\n\ndata: {\"type\":\"response.function_call_arguments.delta\",\"item_id\":\"i\",\"delta\":\"{}\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"x\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"output\":[]}}\n\n"), uint8(2))
	f.Add([]byte(`{"response":{"output":[{"type":"message","content":[{"type":"output_text","text":"x"}]}]}}`), uint8(2))
	readers := map[string]func(io.Reader, *streamState) (any, error){
		"openai": func(r io.Reader, st *streamState) (any, error) {
			return readOpenAIStream(context.Background(), &http.Response{Body: io.NopCloser(r)}, st)
		},
		"anthropic": func(r io.Reader, st *streamState) (any, error) {
			return readAnthropicStream(context.Background(), &http.Response{Body: io.NopCloser(r)}, st)
		},
		"codex": func(r io.Reader, st *streamState) (any, error) { return parseCodexStream(r, "m", st) },
	}
	f.Fuzz(func(t *testing.T, data []byte, n uint8) {
		for name, read := range readers {
			run := func(r io.Reader) string {
				var text bytes.Buffer
				out, err := read(r, &streamState{keepReasoning: true, h: StreamHandler{Text: func(s string) { text.WriteString(s) }}})
				return fmt.Sprintf("%+v\n%v\n%q", jsonOf(out), err, text.String())
			}
			if whole, cut := run(bytes.NewReader(data)), run(inPieces{bytes.NewReader(data), 1 + int(n)}); whole != cut {
				t.Fatalf("%s, at once:\n%s\nin pieces of %d:\n%s", name, whole, 1+int(n), cut)
			}
		}
	})
}

func jsonOf(v any) string {
	b, err := json.Marshal(v)
	return fmt.Sprint(string(b), err)
}
