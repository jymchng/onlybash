package main

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/steadytest"
)

func TestReadPipedStdinData(t *testing.T) {
	data, waited, err := readPipedStdin(strings.NewReader("hello\nworld"), time.Second)
	if err != nil || waited || string(data) != "hello\nworld" {
		t.Fatalf("got %q waited=%v err=%v", data, waited, err)
	}
}

func TestReadPipedStdinIdlePipeGivesUp(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	steadytest.Within(t, "a wait of 50 ms", 2*time.Second, func() {
		data, waited, err := readPipedStdin(r, 50*time.Millisecond)
		if err != nil || !waited || len(data) != 0 {
			t.Fatalf("got %q waited=%v err=%v", data, waited, err)
		}
	})
}

func TestReadPipedStdinSlowWriterAfterFirstByte(t *testing.T) {
	r, w := io.Pipe()
	go func() {
		w.Write([]byte("a"))
		time.Sleep(100 * time.Millisecond)
		w.Write([]byte("b"))
		w.Close()
	}()
	data, waited, err := readPipedStdin(r, 50*time.Millisecond)
	if err != nil || waited || string(data) != "ab" {
		t.Fatalf("got %q waited=%v err=%v", data, waited, err)
	}
}

// As in Claude Code: more than 10 MB is an error, not a prompt no model takes.
func TestReadPipedStdinLimit(t *testing.T) {
	for size, want := range map[int]error{maxPiped: nil, maxPiped + 1: errPiped, maxPiped + 100_000: errPiped} {
		data, _, err := readPipedStdin(io.LimitReader(zeros{}, int64(size)), 10*time.Second)
		if err != want || err == nil && len(data) != size {
			t.Errorf("%d bytes: got %d, %v", size, len(data), err)
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }
