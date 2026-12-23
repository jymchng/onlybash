package steadytest

import (
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"
)

// The clock moves in steps that are small beside one try. With steps of 16 ms
// work of three times the cost was measured as 1.5 and 2 times.
func TestCPUTimeStep(t *testing.T) {
	step := time.Hour
	for range 20 {
		start := cpuTime()
		now := start
		for now == start {
			now = cpuTime()
		}
		step = min(step, now-start)
	}
	if step > tryTime/50 {
		t.Errorf("the clock moves in steps of %v, one try takes %v", step, tryTime)
	}
}

// Work of three times the cost is told from work of the same cost.
func TestRatio(t *testing.T) {
	var sink int
	spin := func(n int) func() {
		return func() {
			for i := range n {
				sink += i ^ sink
			}
		}
	}
	if got := ratio(2, spin(20_000), spin(20_000)); got > 2 {
		t.Errorf("the same work: %.2f times as long", got)
	}
	if got := ratio(2, spin(60_000), spin(20_000)); got <= 2 {
		t.Errorf("three times the work: %.2f times as long", got)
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
