package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

func TestRemoteAddTestLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer box-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "v9", "api_version": 1, "machine_id": "m-box",
			"capabilities": []string{"sessions", "spawn", "events.stream"}})
	}))
	defer box.Close()

	var out, errb strings.Builder
	if code := runRemote([]string{"add", "box", "--url", "http://build:8080"}, &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "plain http://") {
		t.Fatalf("plain http to another machine: %d %q", code, errb.String())
	}
	errb.Reset()
	if code := runRemote([]string{"add", "box", "--url", box.URL, "--allow-spawn", "--max-sessions", "2"}, &out, &errb); code != exitOK {
		t.Fatalf("add: %d %q", code, errb.String())
	}
	raw, _ := os.ReadFile(filepath.Join(home, "settings.json"))
	if !strings.Contains(string(raw), `"allowSpawn": true`) || !strings.Contains(string(raw), `"maxSessions": 2`) {
		t.Fatalf("settings: %s", raw)
	}
	out.Reset()
	if code := runRemote([]string{"test", "box"}, &out, &errb); code != exitError || !strings.Contains(out.String(), "unauthorized") {
		t.Fatalf("test without token: %d %q", code, out.String())
	}
	// login reads the token from stdin.
	r, w, _ := os.Pipe()
	_, _ = w.WriteString("box-secret\n")
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()
	out.Reset()
	if code := runRemote([]string{"login", "box"}, &out, &errb); code != exitOK || strings.Contains(out.String(), "box-secret") {
		t.Fatalf("login: %d %q %q", code, out.String(), errb.String())
	}
	if b, _ := os.ReadFile(filepath.Join(home, "auth.json")); !strings.Contains(string(b), `"remote:box"`) {
		t.Fatalf("auth.json: %s", b)
	}
	if fi, _ := os.Stat(filepath.Join(home, "auth.json")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("auth.json mode %v", fi.Mode())
	}
	out.Reset()
	if code := runRemote([]string{"test", "box"}, &out, &errb); code != exitOK || !strings.Contains(out.String(), "m-box") || !strings.Contains(out.String(), "auth.json") {
		t.Fatalf("test: %d %q", code, out.String())
	}
}

func TestRemoteTargetRoutesThroughProxy(t *testing.T) {
	var paths []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/v1/remote/hosts" {
			_ = json.NewEncoder(w).Encode(map[string]any{"hosts": []map[string]any{{"name": "box", "status": "ready"}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"sessions": []any{}})
	}))
	defer daemon.Close()
	c := client.New(daemon.URL)
	ctx := context.Background()
	if _, _, _, ok := remoteTarget(ctx, c, "ses_local"); ok {
		t.Fatal("plain id taken as remote")
	}
	if _, _, _, ok := remoteTarget(ctx, c, "other:demo"); ok {
		t.Fatal("unknown host taken as remote")
	}
	pc, host, ref, ok := remoteTarget(ctx, c, "box:demo")
	if !ok || host != "box" || ref != "demo" {
		t.Fatalf("box:demo → %v %q %q", ok, host, ref)
	}
	_, _ = pc.ListSessions(ctx, nil)
	if last := paths[len(paths)-1]; last != "/v1/remote/hosts/box/v1/sessions" {
		t.Fatalf("proxied path %q", last)
	}
}
