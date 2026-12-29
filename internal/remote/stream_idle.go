package remote

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// streamIdle ends an event stream on which nothing arrives. The server sends
// a sign of life every 15 s, so the network is gone; without this limit a
// stream over a connection that died without a word stays open for minutes and
// its turn looks as if it still worked. Tests shorten it.
var streamIdle = time.Minute

// watchStream calls end when an event stream stays silent for streamIdle.
func watchStream(resp *http.Response, end func()) {
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return
	}
	b := &idleBody{ReadCloser: resp.Body, idle: streamIdle}
	b.t = time.AfterFunc(b.idle, func() {
		b.silent.Store(true)
		end()
	})
	resp.Body = b
}

type idleBody struct {
	io.ReadCloser
	idle   time.Duration
	t      *time.Timer
	silent atomic.Bool
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.t.Reset(b.idle)
	}
	if err != nil && b.silent.Load() {
		err = errs.Errorf("nothing has arrived for %s", b.idle)
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.t.Stop()
	return b.ReadCloser.Close()
}
