package client

import (
	"bytes"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// FuzzEventStream (card #480): the events of a turn and the notices of a
// daemon are read or refused, and the stream always comes to its end.
func FuzzEventStream(f *testing.F) {
	f.Add([]byte("id: 3\ndata: {\"type\":\"model.delta\",\"data\":{\"text\":\"a\"}}\n\n: ping\n\nid: x\ndata: {\"seq\":9,\"type\":\"events.gap\"}\n\n"))
	f.Add([]byte("data: {\"type\":3}\n\n"))
	f.Add([]byte("data: null\r\n\r\ndata: {}\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		body := func() *http.Response { return &http.Response{Body: io.NopCloser(bytes.NewReader(data))} }
		ev := &EventStream{Events: make(chan *core.Event, 16), Errs: make(chan error, 1), Done: make(chan struct{}), resp: body()}
		go ev.pump()
		var last int64
		for e := range ev.Events {
			if e == nil {
				t.Fatal("an event that is none")
			}
			last = max(last, e.Seq)
		}
		<-ev.Errs
		if ev.LastSeq() > last {
			t.Fatalf("would go on after %d, but only %d came", ev.LastSeq(), last)
		}
		n := &NotificationStream{Notifications: make(chan Notification, 32), Errs: make(chan error, 1), Done: make(chan struct{}), resp: body()}
		go n.pump()
		for range n.Notifications {
		}
		select {
		case <-n.Done:
		case <-time.After(5 * time.Second):
			t.Fatal("no end")
		}
	})
}
