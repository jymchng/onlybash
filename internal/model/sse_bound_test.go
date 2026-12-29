package model

import (
	"strings"
	"testing"
)

func TestStreamHasAnEnd(t *testing.T) {
	old := maxStream
	maxStream = 1000
	defer func() { maxStream = old }()
	r := newSSEReader(strings.NewReader(strings.Repeat("data: x\n", 1000)))
	n := 0
	for {
		if _, err := r.next(1 << 10); err != nil {
			if !strings.Contains(err.Error(), "the answer is larger than") || n != 125 {
				t.Fatalf("after %d lines: %v", n, err)
			}
			return
		}
		n++
	}
}
