package remote

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
)

func infoServer(t *testing.T, tls bool, token string, info map[string]any) *httptest.Server {
	t.Helper()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" && r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unauthorized", "message": "missing or invalid bearer token"}})
			return
		}
		_ = json.NewEncoder(w).Encode(info)
	})
	var ts *httptest.Server
	if tls {
		ts = httptest.NewTLSServer(h)
	} else {
		ts = httptest.NewServer(h)
	}
	t.Cleanup(ts.Close)
	return ts
}

var current = map[string]any{"version": "v9", "api_version": 1, "machine_id": "m-b",
	"capabilities": []string{"sessions", "spawn", "events.stream"}}

func reg(hosts map[string]config.RemoteHost, authDir string) *Registry {
	return New(func() (map[string]config.RemoteHost, error) { return hosts, nil }, authDir)
}

func TestHandshakeAcceptsCompatibleServer(t *testing.T) {
	ts := infoServer(t, false, "tok", current)
	r := reg(map[string]config.RemoteHost{"box": {URL: ts.URL, Token: "tok"}}, "")
	chk := r.Check(context.Background(), "box", false)
	if !chk.Usable() || chk.MachineID != "m-b" || chk.Version != "v9" || chk.APIVersion != 1 {
		t.Fatalf("check: %+v", chk)
	}
}

func TestHandshakeRefusals(t *testing.T) {
	old := infoServer(t, false, "", map[string]any{"version": "v0"})
	noStream := infoServer(t, false, "", map[string]any{"api_version": 1, "capabilities": []string{"sessions"}})
	authed := infoServer(t, false, "right", current)
	tlsSrv := infoServer(t, true, "", current)
	r := reg(map[string]config.RemoteHost{
		"old":      {URL: old.URL},
		"nostream": {URL: noStream.URL},
		"badtoken": {URL: authed.URL, Token: "wrong"},
		"tls":      {URL: tlsSrv.URL},
		"plain":    {URL: "http://build-box.example.com:8443"},
		"down":     {URL: "http://127.0.0.1:1"},
	}, "")
	cases := map[string][2]string{
		"old":      {StatusIncompatible, "incompatible api_version 0"},
		"nostream": {StatusIncompatible, "events.stream"},
		"badtoken": {StatusUnauthorized, "unauthorized"},
		"tls":      {StatusUnreachable, "TLS: unknown authority"},
		"plain":    {StatusMisconfigure, "plain http://"},
		"down":     {StatusUnreachable, "connection refused"},
	}
	for name, want := range cases {
		chk := r.Check(context.Background(), name, true)
		if chk.Status != want[0] || !strings.Contains(chk.Reason, want[1]) {
			t.Errorf("%s: %+v want %v", name, chk, want)
		}
		if strings.Contains(chk.Reason, "wrong") {
			t.Errorf("%s: token in reason %q", name, chk.Reason)
		}
	}
	if _, _, err := r.Usable(context.Background(), "old", false); err == nil {
		t.Fatal("incompatible host usable")
	}
}

func TestRemoteHostTokenSources(t *testing.T) {
	dir := t.TempDir()
	if err := auth.NewStore(dir).Put(AuthKey("stored"), auth.Credential{Type: "remote", Key: "from-auth"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOX_TOKEN", "from-env")
	r := reg(map[string]config.RemoteHost{
		"inline": {URL: "https://a", Token: "inline-tok"},
		"env":    {URL: "https://a", TokenEnv: "BOX_TOKEN"},
		"helper": {URL: "https://a", TokenHelper: "echo from-helper"},
		"stored": {URL: "https://a"},
		"none":   {URL: "https://a"},
	}, dir)
	want := map[string][2]string{
		"inline": {"inline-tok", "token"}, "env": {"from-env", "tokenEnv"}, "helper": {"from-helper", "tokenHelper"},
		"stored": {"from-auth", "auth.json"}, "none": {"", ""},
	}
	for name, w := range want {
		tok, src, err := r.Token(name)
		if err != nil || tok != w[0] || src != w[1] {
			t.Errorf("%s: %q %q %v want %v", name, tok, src, err, w)
		}
	}
}

func TestValidateURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://box:8443": true, "http://127.0.0.1:8080": true, "http://localhost:9": true, "http://[::1]:9": true,
		"http://box:8080": false, "ftp://box": false, "box:8080": false, "": false,
	} {
		if _, err := ValidateURL(raw); (err == nil) != ok {
			t.Errorf("%q: err=%v want ok=%v", raw, err, ok)
		}
	}
}

// A failed handshake is not reused for long: a host that comes back is
// usable within seconds, while a passing one is cached for a minute.
func TestCheckCachesFailuresBriefly(t *testing.T) {
	var up atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(current)
	}))
	defer ts.Close()
	now := time.Now()
	r := reg(map[string]config.RemoteHost{"box": {URL: ts.URL}}, "")
	r.now = func() time.Time { return now }
	if r.Check(context.Background(), "box", false).Usable() {
		t.Fatal("down host usable")
	}
	up.Store(true)
	now = now.Add(failTTL + time.Millisecond)
	if !r.Check(context.Background(), "box", false).Usable() {
		t.Fatal("host back up still cached as down")
	}
	up.Store(false)
	now = now.Add(10 * time.Second)
	if !r.Check(context.Background(), "box", false).Usable() {
		t.Fatal("passing check not reused")
	}
}

// The proxy's requests share the client's transport, so its connections. A
// kept transport ends with what it was made for: after a change of the url or
// the token, and after the host is removed, it takes no request, what was
// under way ends and its idle connections are closed (card #322).
func TestHostTransportEndsWithItsHost(t *testing.T) {
	var open atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		if r.URL.Path == "/stream" {
			<-r.Context().Done()
		}
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		switch s {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed:
			open.Add(-1)
		}
	}
	srv.Start()
	defer srv.Close()
	for what, change := range map[string]func(map[string]config.RemoteHost){
		"url": func(h map[string]config.RemoteHost) {
			h["box"] = config.RemoteHost{URL: "http://127.0.0.1:1", Token: "a"}
		},
		"token":   func(h map[string]config.RemoteHost) { h["box"] = config.RemoteHost{URL: srv.URL, Token: "b"} },
		"ssh":     func(h map[string]config.RemoteHost) { h["box"] = config.RemoteHost{SSH: "me@box"} },
		"removed": func(h map[string]config.RemoteHost) { delete(h, "box") },
	} {
		t.Run(what, func(t *testing.T) {
			hosts := map[string]config.RemoteHost{"box": {URL: srv.URL, Token: "a"}}
			r := New(func() (map[string]config.RemoteHost, error) { return hosts, nil }, t.TempDir())
			defer r.Close()
			ctx := context.Background()
			old, err := r.HTTPTransport(ctx, "box")
			if same, err2 := r.HTTPTransport(ctx, "box"); err != nil || err2 != nil || same != old {
				t.Fatalf("not shared: %v %v", err, err2)
			}
			get := func(path string) (*http.Response, error) {
				req, _ := http.NewRequest("GET", srv.URL+path, nil)
				return old.RoundTrip(req)
			}
			stream, err := get("/stream")
			if err != nil {
				t.Fatal(err)
			}
			for range 5 {
				resp, err := get("/")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
			if n := open.Load(); n != 2 {
				t.Fatalf("%d connections, want 2", n)
			}
			change(hosts)
			r.CloseIdle(time.Hour, nil) // the daemon's sweep; nobody asked for the host
			if _, err := io.ReadAll(stream.Body); err == nil {
				t.Fatal("the stream on the old connection goes on")
			}
			if _, err := get("/"); err == nil {
				t.Fatal("the old transport still takes requests")
			}
			for end := time.Now().Add(10 * time.Second); open.Load() != 0; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("%d connections left", open.Load())
				}
			}
			if now, err := r.HTTPTransport(ctx, "box"); (what == "url" || what == "token") && (err != nil || now == old) {
				t.Fatalf("new transport: %v, old one again: %v", err, now == old)
			} else if what == "removed" && err == nil {
				t.Fatal("a removed host has a transport")
			}
		})
	}
}

// A helper that prints another token each time does not cut what is under way.
func TestTokenHelperKeepsTheConnections(t *testing.T) {
	t.Chdir(t.TempDir())
	token := func(s string) {
		if err := os.WriteFile("token.txt", []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	show := "cat token.txt"
	if runtime.GOOS == "windows" {
		show = "type token.txt"
	}
	hosts := map[string]config.RemoteHost{"box": {URL: "http://127.0.0.1:1", TokenHelper: show}}
	r := New(func() (map[string]config.RemoteHost, error) { return hosts, nil }, t.TempDir())
	defer r.Close()
	token("one")
	a, err := r.HTTPTransport(context.Background(), "box")
	token("two")
	b, err2 := r.HTTPTransport(context.Background(), "box")
	if err != nil || err2 != nil || a != b {
		t.Fatalf("%v %v, shared: %v", err, err2, a == b)
	}
}

// What answers at the address may be no OnlyBash at all: the reason says so in
// one line, without the page and without its control characters.
func TestReasonOfSomethingElse(t *testing.T) {
	for _, c := range []struct {
		status     int
		body, want string
	}{
		{200, "<html>\n<h1>Welcome</h1></html>", "something else than OnlyBash answers at this address"},
		{404, "<h1>Not \x1b[31mfound</h1>\n<p>more", "HTTP 404, and not from OnlyBash: <h1>Not "},
		{500, `{"error":{"code":"internal","message":"disk full"}}`, "HTTP 500: disk full"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		r := New(func() (map[string]config.RemoteHost, error) {
			return map[string]config.RemoteHost{"box": {URL: srv.URL}}, nil
		}, "")
		got := r.Check(t.Context(), "box", true)
		if got.Status != StatusUnreachable || !strings.HasPrefix(got.Reason, c.want) || strings.ContainsAny(got.Reason, "\n\x1b") {
			t.Errorf("%d: %q", c.status, got.Reason)
		}
		r.Close()
		srv.Close()
	}
}
