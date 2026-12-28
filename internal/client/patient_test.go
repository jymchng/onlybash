package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A request may take as long as its caller says: a summary of a long
// conversation takes more than the minute that others get (card #486).
func TestCallersDeadlineCounts(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(300 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	c.http.Timeout = 50 * time.Millisecond // for the default minute
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := c.CompactSession(ctx, "ses_1", ""); err != nil {
		t.Errorf("a caller that waits 30 seconds: %v", err)
	}
	if _, err := c.CompactSession(context.Background(), "ses_1", ""); err == nil {
		t.Error("a caller without a limit waited longer than the client's own")
	}
	c = New(srv.URL, WithHTTPClient(&http.Client{Timeout: 50 * time.Millisecond}))
	if _, err := c.CompactSession(ctx, "ses_1", ""); err == nil {
		t.Error("the limit of a client that was given does not hold")
	}
}
