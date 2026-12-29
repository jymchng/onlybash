package aws

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"testing"
)

// The messages of AWS's own tests:
// github.com/awslabs/aws-c-event-stream/blob/main/tests/message_deserializer_test.c
func TestEventStreamPublishedMessages(t *testing.T) {
	for _, c := range []struct {
		name, hex, payload string
		headers            map[string]string
	}{
		{"empty", "000000100000000005c248eb7d98c8ff", "", nil},
		{"data", "0000001d00000000fd528c5a7b27666f6f273a27626172277dc3653936", "{'foo':'bar'}", nil},
		{"one header", "0000003d0000002007fd83960c636f6e74656e742d747970650700106170706c69636174696f6e2f6a736f6e7b27666f6f273a27626172277d8d9c08b1", "{'foo':'bar'}", map[string]string{"content-type": "application/json"}},
	} {
		raw, err := hex.DecodeString(c.hex)
		if err != nil {
			t.Fatal(err)
		}
		s := NewEventStream(bytes.NewReader(append(bytes.Clone(raw), raw...)))
		for range 2 {
			ev, err := s.Next()
			if err != nil || string(ev.Payload) != c.payload || !maps.Equal(ev.Headers, c.headers) {
				t.Errorf("%s: %q %v %v", c.name, ev.Payload, ev.Headers, err)
			}
		}
		if _, err := s.Next(); err != io.EOF {
			t.Errorf("%s: at the end: %v", c.name, err)
		}
		if got := AppendEvent(nil, c.headers, []byte(c.payload)); !bytes.Equal(got, raw) {
			t.Errorf("%s: AppendEvent makes %x", c.name, got)
		}
		for i := range raw {
			bad := bytes.Clone(raw)
			bad[i] ^= 0x40
			if ev, err := NewEventStream(bytes.NewReader(bad)).Next(); err == nil {
				t.Errorf("%s: byte %d changed: %q is taken", c.name, i, ev.Payload)
			}
		}
		for n := 1; n < len(raw); n++ {
			if _, err := NewEventStream(bytes.NewReader(raw[:n])).Next(); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("%s: cut after %d bytes: %v", c.name, n, err)
			}
		}
	}
}

func FuzzEventStream(f *testing.F) {
	f.Add(AppendEvent(nil, map[string]string{":event-type": "chunk"}, []byte("{}")))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := NewEventStream(bytes.NewReader(b))
		for {
			if _, err := s.Next(); err != nil {
				return
			}
		}
	})
}
