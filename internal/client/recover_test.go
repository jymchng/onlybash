package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRequestGoesToTheNextServerOnlyWhenItWasNotSent(t *testing.T) {
	var got, cut atomic.Int32
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "hello") {
			got.Add(1)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer next.Close()
	gone := httptest.NewServer(nil)
	gone.Close()
	c := New(gone.URL, WithRecover(func(context.Context) (string, error) { return next.URL, nil }))
	if err := c.do(context.Background(), "POST", "/x", map[string]string{"a": "hello"}, nil); err != nil {
		t.Fatal(err)
	}
	if got.Load() != 1 || c.BaseURL() != next.URL {
		t.Fatalf("%d requests arrived, client at %s", got.Load(), c.BaseURL())
	}

	cutter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cut.Add(1)
		panic(http.ErrAbortHandler)
	}))
	defer cutter.Close()
	c.Rebind(cutter.URL)
	err := c.do(context.Background(), "POST", "/x", map[string]string{"a": "hello"}, nil)
	if err == nil || err.Error() != errCutOff.Error() || cut.Load() != 1 || got.Load() != 1 {
		t.Fatalf("%v; sent %d and %d times", err, cut.Load(), got.Load())
	}
}

func TestFailedRecoveryIsSaidPlainlyAndNotRepeatedAtOnce(t *testing.T) {
	gone := httptest.NewServer(nil)
	gone.Close()
	tries := 0
	stopped := errors.New("the daemon was stopped")
	c := New(gone.URL, WithRecover(func(context.Context) (string, error) { tries++; return "", stopped }))
	for range 3 {
		if err := c.do(context.Background(), "GET", "/x", nil, nil); err == nil || err.Error() != stopped.Error() {
			t.Fatal(err)
		}
	}
	if tries != 1 {
		t.Fatalf("%d recoveries", tries)
	}
}

func TestTurnThatTheNextServerDoesNotKnowIsSaidAtOnce(t *testing.T) {
	next := httptest.NewServer(http.NotFoundHandler())
	defer next.Close()
	c := New(next.URL, WithRecover(func(context.Context) (string, error) { return next.URL, nil }))
	if err := c.FollowEvents(context.Background(), "tsk_x", 3, nil); err == nil || err.Error() != errLost.Error() {
		t.Fatal(err)
	}
}

// A client that is being ended does not start the daemon again (card #263).
func TestRequestWithoutRecovery(t *testing.T) {
	gone := httptest.NewServer(nil)
	gone.Close()
	tries := 0
	c := New(gone.URL, WithRecover(func(context.Context) (string, error) { tries++; return gone.URL, nil }))
	err := c.do(WithoutRecovery(context.Background()), "POST", "/x", map[string]string{"a": "b"}, nil)
	if err == nil || err.Error() != errStopped.Error() || tries != 0 {
		t.Fatalf("%v, %d recoveries", err, tries)
	}
}
