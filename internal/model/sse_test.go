package model

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

// The 16 MB line limit is kept: exactly the limit is accepted, one byte more
// fails as the scanner did (PRD-039 S39-3).
func TestSSEReaderLineLimit(t *testing.T) {
	const max = 16 << 20
	line := func(n int) string { return "data: " + strings.Repeat("a", n-len("data: ")) + "\n\n" }
	if _, err := newSSEReader(strings.NewReader(line(max))).next(max); err != nil {
		t.Fatalf("line at the limit: %v", err)
	}
	if _, err := newSSEReader(strings.NewReader(line(max + 1))).next(max); !errors.Is(err, bufio.ErrTooLong) {
		t.Fatalf("line over the limit: %v", err)
	}
}

// Non-data lines are skipped, empty payloads are skipped and a last line
// without a newline is still read.
func TestSSEReaderLines(t *testing.T) {
	body := ": keep-alive\nevent: ping\ndata:   {" + `"a":1}` + "  \r\n\ndata:\ndata: [DONE]"
	sse := newSSEReader(strings.NewReader(body))
	var got []string
	for {
		data, err := sse.next(1 << 20)
		if err != nil {
			break
		}
		got = append(got, string(data))
	}
	want := []string{`{"a":1}`, "[DONE]"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %q, want %q", got, want)
	}
}
