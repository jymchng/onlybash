package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/remote"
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
	if fi, _ := os.Stat(filepath.Join(home, "auth.json")); goruntime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("auth.json mode %v", fi.Mode())
	}
	out.Reset()
	if code := runRemote([]string{"test", "box"}, &out, &errb); code != exitOK || !strings.Contains(out.String(), "m-box") || !strings.Contains(out.String(), "auth.json") {
		t.Fatalf("test: %d %q", code, out.String())
	}
}

// remote test says which provider a host has, or that none is ready there and
// how to set one up (card #320).
func TestRemoteTestNamesTheProvider(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	models := ""
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(models))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "v9", "api_version": 1, "machine_id": "m-box",
			"capabilities": []string{"sessions", "spawn", "events.stream"}})
	}))
	defer box.Close()
	if code, _, errOut := run("remote", "add", "box", "--url", box.URL); code != exitOK {
		t.Fatal(errOut)
	}
	t.Setenv("BOX_TOKEN", "x")
	if code, _, errOut := run("config", "set", "remoteHosts.box.tokenEnv", "BOX_TOKEN"); code != exitOK {
		t.Fatal(errOut)
	}
	for _, c := range []struct{ models, want, not string }{
		{`{"provider":"gw","providers":[{"name":"gw","active":true,"configured":true}]}`, "provider: gw, ready", "!"},
		{`{"provider":"anthropic","providers":[{"name":"anthropic","active":true},{"name":"openai"}]}`, "no provider is ready there", "provider:"},
		{`{"provider":"anthropic","providers":[{"name":"anthropic","active":true},{"name":"openai"}]}`, "onlybash config add-provider NAME", "provider:"},
		{`{"provider":"anthropic","providers":[{"name":"anthropic","active":true},{"name":"gw","configured":true}]}`, "onlybash config set provider gw", "no provider is ready"},
		{`not json`, "m-box", "!"},
	} {
		models = c.models
		code, out, errOut := run("remote", "test", "box")
		if code != exitOK || !strings.Contains(out, c.want) || strings.Contains(out, c.not) {
			t.Errorf("%s: %d %q %q, want %q and not %q", c.models, code, out, errOut, c.want, c.not)
		}
	}
	models = `{"provider":"anthropic","providers":[{"name":"anthropic","active":true}]}`
	if _, out, _ := run("remote", "test", "--json", "box"); !strings.Contains(out, `"provider_ready": false`) {
		t.Errorf("json: %s", out)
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

func TestVersionJSONAndDaemonKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	var out, errb strings.Builder
	if code := runCLI([]string{"version", "--json"}, &out, &errb); code != 0 || !strings.Contains(out.String(), `"api_version": 1`) {
		t.Fatalf("version --json: %d %q", code, out.String())
	}
	out.Reset()
	// Into a pipe (not a terminal), the key is printed for the SSH host.
	if code := runCLI([]string{"daemon", "key"}, &out, &errb); code != 0 || len(strings.TrimSpace(out.String())) < 16 {
		t.Fatalf("daemon key: %d %q %q", code, out.String(), errb.String())
	}
	key, _ := os.ReadFile(filepath.Join(home, "daemon", "control.key"))
	if strings.TrimSpace(out.String()) != strings.TrimSpace(string(key)) {
		t.Fatal("daemon key differs from control.key")
	}
}

func TestRemoteAddSSH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	var out, errb strings.Builder
	if code := runRemote([]string{"add", "lab", "--ssh", "me@lab", "--ssh-option", "ProxyCommand=nc %h %p"}, &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "ProxyCommand") {
		t.Fatalf("ProxyCommand: %d %q", code, errb.String())
	}
	errb.Reset()
	if code := runRemote([]string{"add", "lab", "--ssh", "me@lab", "--url", "https://x"}, &out, &errb); code != exitUsage {
		t.Fatalf("both url and ssh: %d", code)
	}
	if code := runRemote([]string{"add", "lab", "--ssh", "me@lab", "--ssh-option", "Port=2222", "--install", "--allow-spawn"}, &out, &errb); code != exitOK {
		t.Fatalf("add: %d %q", code, errb.String())
	}
	raw, _ := os.ReadFile(filepath.Join(home, "settings.json"))
	for _, want := range []string{`"ssh": "me@lab"`, `"Port=2222"`, `"install": true`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("settings miss %s: %s", want, raw)
		}
	}
	if strings.Contains(out.String(), "remote login") {
		t.Fatalf("ssh host told to log in: %q", out.String())
	}
}

// On Windows an SSH host is saved with a warning, and testing it says why it
// cannot work; elsewhere there is no warning.
func TestRemoteSSHOnWindows(t *testing.T) {
	old := remoteGOOS
	t.Cleanup(func() { remoteGOOS = old })
	t.Cleanup(remote.SetSSHCommand(filepath.Join(t.TempDir(), "no-such-ssh")))
	for _, goos := range []string{"windows", "linux", "darwin"} {
		remoteGOOS = goos
		home := t.TempDir()
		t.Setenv("ONLYBASH_HOME", home)
		t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
		var out, errb strings.Builder
		if code := runRemote([]string{"add", "lab", "--ssh", "me@lab"}, &out, &errb); code != exitOK {
			t.Fatalf("%s add: %d %q", goos, code, errb.String())
		}
		if raw, _ := os.ReadFile(filepath.Join(home, "settings.json")); !strings.Contains(string(raw), `"ssh": "me@lab"`) {
			t.Fatalf("%s not saved: %s", goos, raw)
		}
		warned := strings.Contains(errb.String(), "warning: "+remote.ErrSSHOnWindows.Error())
		if warned != (goos == "windows") || (!warned && errb.String() != "") {
			t.Fatalf("%s warning: %q", goos, errb.String())
		}
		out.Reset()
		code := runRemote([]string{"test", "lab"}, &out, &errb)
		refused := strings.Contains(out.String(), remote.ErrSSHOnWindows.Error())
		if code != exitError || refused != (goos == "windows") || refused == strings.Contains(out.String(), "no-such-ssh") {
			t.Fatalf("%s test: %d %q", goos, code, out.String())
		}
	}
}
