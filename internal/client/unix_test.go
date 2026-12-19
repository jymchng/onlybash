package client

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

// An SSH host's API comes over a Unix socket (PRD-013).
func TestClientOverUnixSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "api.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" || r.URL.Path != "/v1/runtime/info" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "v1", "api_version": 1, "machine_id": "over-unix"})
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	c := New("http://onlybash-ssh", WithToken("k"), WithHTTPClient(UnixHTTPClient(sock, 0)))
	info, err := c.RuntimeInfo(context.Background())
	if err != nil || info.MachineID != "over-unix" {
		t.Fatalf("%+v %v", info, err)
	}
}
