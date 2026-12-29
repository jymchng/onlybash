// Package lab has a server for tests whose client connects again by itself, as
// a browser and a terminal do.
package lab

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// closeLimit is how long the end of a server may take; its test shortens it.
var closeLimit = 20 * time.Second

// Serve starts a server that ends with the test.
//
// httptest.Server.Close waits for every open request. A client that comes back
// between CloseClientConnections and Close gets a new stream, for which Close
// then waits without end. So the connections are cut until Close is through.
func Serve(t testing.TB, h http.Handler) *httptest.Server {
	var mu sync.Mutex
	open := map[string]int{}
	count := func(what string, n int) {
		mu.Lock()
		defer mu.Unlock()
		if open[what] += n; open[what] == 0 {
			delete(open, what)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		what := r.Method + " " + r.URL.Path
		count(what, 1)
		defer count(what, -1)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { srv.Close(); close(done) }()
		for end := time.Now().Add(closeLimit); time.Now().Before(end); {
			srv.CloseClientConnections()
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
		mu.Lock()
		defer mu.Unlock()
		var still []string
		for what, n := range open {
			still = append(still, fmt.Sprintf("%s (%d)", what, n))
		}
		slices.Sort(still)
		t.Errorf("the server of this test did not end within %s; still open: %s", closeLimit, strings.Join(still, ", "))
	})
	return srv
}
