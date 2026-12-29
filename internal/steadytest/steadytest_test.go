package steadytest

import (
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync"
	"testing"
)

// It tells one allocation from two, and a long one from a short one.
func TestAllocated(t *testing.T) {
	var sink [][]byte
	alloc := func(times, size int) func() {
		return func() {
			sink = sink[:0]
			for range times {
				sink = append(sink, make([]byte, size))
			}
		}
	}
	for _, c := range []struct{ times, size int }{{0, 0}, {1, 1024}, {2, 1024}, {1, 1 << 20}} {
		if n, b := Allocated(alloc(c.times, c.size)); n != uint64(c.times) || b != uint64(c.times*c.size) {
			t.Errorf("%d of %d bytes: counted %d and %d bytes", c.times, c.size, n, b)
		}
	}
}

// What a pool loses by chance with -race does not count.
func TestAllocatedWithAPool(t *testing.T) {
	pool := sync.Pool{New: func() any { return new([32 << 10]byte) }}
	for range 20 {
		if n, b := Allocated(func() { pool.Put(pool.Get()) }); n > 0 {
			t.Fatalf("counted %d and %d bytes", n, b)
		}
	}
}

// A server that another test closes just as a request is answered does not
// fail that request.
func TestSeparateConnections(t *testing.T) {
	tr := http.DefaultTransport.(*http.Transport)
	t.Cleanup(func() { tr.DisableKeepAlives = false })
	SeparateConnections()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	// Called before the caller has its response, when that has no body.
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{PutIdleConn: func(error) {
		httptest.NewServer(http.NotFoundHandler()).Close()
	}})
	for range 50 {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
}
