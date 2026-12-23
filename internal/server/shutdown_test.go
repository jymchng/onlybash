//go:build unix

package server

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// slowModel answers only when its turn is stopped.
type slowModel struct {
	*model.Fake
	asked chan struct{}
}

func (p *slowModel) CompleteStream(ctx context.Context, _ model.Request, _ model.StreamHandler) (*model.Response, error) {
	close(p.asked)
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestStopDoesNotWaitForOpenStreams stops a server while a terminal follows
// its notifications and a turn: it ends at once, and the terminal still hears
// how the turn ended.
func TestStopDoesNotWaitForOpenStreams(t *testing.T) {
	p := &slowModel{Fake: answers(1), asked: make(chan struct{})}
	srv := crashServer(t, filepath.Join(t.TempDir(), "d"), p, nil)
	crashSeed(t, srv)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, ln) }()

	c := client.New("http://" + ln.Addr().String())
	notes, err := c.StreamNotifications(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer notes.Close()
	crashTask(t, srv, "tsk_long", "hi")
	if err := srv.executor.Run(context.Background(), "tsk_long"); err != nil {
		t.Fatal(err)
	}
	<-p.asked
	last := make(chan string, 1)
	go func() {
		typ := ""
		_ = c.FollowEvents(context.Background(), "tsk_long", 0, func(ev *core.Event) { typ = ev.Type })
		last <- typ
	}()
	time.Sleep(200 * time.Millisecond) // both streams are open

	began := time.Now()
	stop()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if d := time.Since(began); d > 5*time.Second {
		t.Fatalf("stopping took %s", d)
	}
	if typ := <-last; typ != "task.cancelled" {
		t.Fatalf("the turn's stream ended with %q", typ)
	}
}
