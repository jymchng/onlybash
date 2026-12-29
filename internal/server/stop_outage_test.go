package server

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// A server stops while its database is away, refused or silent, and a turn that has
// ended waits to be stored. Another server ends that turn (card #530).
func TestTheServerStopsWhileTheDatabaseIsAwayPostgres(t *testing.T) {
	for _, silent := range []bool{false, true} {
		name := "it refuses"
		if silent {
			name = "it is silent"
		}
		t.Run(name, func(t *testing.T) {
			dsn := postgresURL(t)
			st, l := lineTo(t, dsn)
			m := newHeldModel()
			w := newHarnessWith(t, m.answer, Options{Store: st, leaseTTL: shortLease})
			id := w.mustSubmit("", "a long one", nil)
			<-m.entered
			if silent {
				l.silent.Store(true)
				defer l.silent.Store(false)
			} else {
				l.cut(true)
			}
			close(m.release)
			time.Sleep(500 * time.Millisecond)

			began, stopped := time.Now(), make(chan struct{})
			go func() { _ = w.srv.Close(); close(stopped) }()
			select {
			case <-stopped:
				t.Logf("stopped after %s", time.Since(began).Round(100*time.Millisecond))
			case <-time.After(20 * time.Second):
				buf := make([]byte, 1<<20)
				buf = buf[:runtime.Stack(buf, true)]
				l.silent.Store(false)
				l.cut(false)
				<-stopped
				t.Fatalf("it does not stop\n%s", buf)
			}

			l.silent.Store(false)
			l.cut(false)
			other := openPostgresAt(t, dsn)
			newHarnessWith(t, okProvider, Options{Store: other, leaseTTL: shortLease})
			var got *core.Task
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				var err error
				if got, err = other.GetTask(context.Background(), id); err == nil && got.State.Terminal() {
					return
				}
			}
			t.Errorf("nobody ended its turn: %+v", got)
		})
	}
}
