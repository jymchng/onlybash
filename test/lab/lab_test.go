package lab

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// ends runs what Cleanup was given, and keeps what it says.
type ends struct {
	testing.TB
	last func()
	said string
}

func (e *ends) Cleanup(f func())                  { e.last = f }
func (e *ends) Errorf(format string, args ...any) { e.said = fmt.Sprintf(format, args...) }

// Clients that connect again at once do not hold the end of the server.
func TestEndsThoughClientsComeBack(t *testing.T) {
	e := &ends{TB: t}
	srv := Serve(e, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	var clients sync.WaitGroup
	streams := make(chan struct{}, 1000)
	for range 8 {
		clients.Go(func() {
			for {
				res, err := http.Get(srv.URL + "/stream")
				if err != nil && strings.Contains(err.Error(), "refused") {
					return
				}
				if err == nil {
					select {
					case streams <- struct{}{}:
					default:
					}
					_, _ = io.Copy(io.Discard, res.Body)
					_ = res.Body.Close()
				}
			}
		})
	}
	for range 8 {
		<-streams
	}
	began := time.Now()
	e.last()
	if took := time.Since(began); e.said != "" || took > 10*time.Second {
		t.Errorf("it took %s and said %q", took, e.said)
	}
	clients.Wait()
}

// One that hangs all the same says where.
func TestSaysWhatIsStillOpen(t *testing.T) {
	defer func(d time.Duration) { closeLimit = d }(closeLimit)
	closeLimit = 300 * time.Millisecond
	hold := make(chan struct{})
	e := &ends{TB: t}
	srv := Serve(e, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hold }))
	go func() { _, _ = http.Post(srv.URL+"/v1/tasks", "", nil) }()
	time.Sleep(50 * time.Millisecond)
	e.last()
	close(hold)
	if !strings.Contains(e.said, "still open: POST /v1/tasks (1)") {
		t.Errorf("it says %q", e.said)
	}
}
