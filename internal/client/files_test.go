package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A redirect does not take a file elsewhere.
func TestAFileIsNotRedirected(t *testing.T) {
	got := 0
	third := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		got++
		_, _ = w.Write([]byte(`{"path":"/x"}`))
	}))
	defer third.Close()
	for _, to := range []string{third.URL + "/v1/files/x", "/v1/files/x"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/v1/remote/hosts/gpu/") {
				got++
				_, _ = w.Write([]byte(`{"path":"/x"}`))
				return
			}
			http.Redirect(w, r, to, http.StatusTemporaryRedirect)
		}))
		c := New(srv.URL, WithToken("t")).Rebase("/v1/remote/hosts/gpu")
		if path, err := c.SendFile(context.Background(), strings.Repeat("a", 32), "x", []byte("x")); err == nil || !strings.Contains(err.Error(), "redirect") {
			t.Errorf("%s: %q %v", to, path, err)
		}
		if err := c.SendPicture(context.Background(), strings.Repeat("a", 32), []byte("x")); err == nil {
			t.Errorf("%s: a picture went on", to)
		}
		srv.Close()
	}
	if got != 0 {
		t.Errorf("%d were sent on", got)
	}
}
