package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A server can repeat what it was given as it refuses. No text about it has that.
func TestRefusalWithoutCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(w, "wrong: %s, %s, %s, but level info", r.Header.Get("X-Key"), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), r.URL.RawQuery)
	}))
	defer srv.Close()
	t.Setenv("OTHER_PASSWORD", "given-by-shell")
	stdio := ServerConfig{Command: "sh", Args: []string{"-c", `echo "no: $DB_TOKEN $OTHER_PASSWORD $2, but $LEVEL" >&2`, "x", "--api-key", "given-as-flag"},
		Env: map[string]string{"DB_TOKEN": "given-by-env", "LEVEL": "level info"}}
	token := func(context.Context) (string, error) { return "given-by-signin", nil }
	for name, c := range map[string]struct {
		cfg   ServerConfig
		token TokenSource
	}{
		"http":  {cfg: ServerConfig{URL: srv.URL + "?api_key=given%2Dhere", Headers: map[string]string{"X-Key": "given-in-header", "Authorization": "Bearer given-bearer"}}},
		"oauth": {cfg: ServerConfig{URL: srv.URL, Auth: "oauth"}, token: token},
		"sse":   {cfg: ServerConfig{Type: TypeSSE, URL: srv.URL, Headers: map[string]string{"X-Key": "given-in-header"}}},
		"ws":    {cfg: ServerConfig{Type: TypeWS, URL: "ws" + strings.TrimPrefix(srv.URL, "http"), Headers: map[string]string{"X-Key": "given-in-header"}}},
		"stdio": {cfg: stdio},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ConnectWithToken(t.Context(), c.cfg, t.TempDir(), "test", c.token)
			if err == nil || strings.Contains(err.Error(), "given") || !strings.Contains(err.Error(), "***") || !strings.Contains(err.Error(), "but level info") {
				t.Errorf("%v", err)
			}
		})
	}
	// The kind of the error stays.
	var no refusedError
	if _, err := ConnectWithToken(t.Context(), ServerConfig{URL: srv.URL, Headers: map[string]string{"X-Key": "given-in-header"}}, "", "test", nil); !errors.As(err, &no) {
		t.Errorf("not a refusal any more: %v", err)
	}
}
