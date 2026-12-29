package web

import (
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// The rows of the threat model in docs/web.md, each tried.

func TestAnotherSiteInTheSameBrowser(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	send := "/web/sessions/" + k.SessionID + "/send"
	msg := map[string]string{"text": "delete everything", "id": "abcdefgh"}
	set := func(name, value string) func(*http.Request) {
		return func(r *http.Request) {
			if r.Header.Del(name); value != "" {
				r.Header.Set(name, value)
			}
		}
	}
	host := func(h string) func(*http.Request) {
		return func(r *http.Request) { r.Host = h; r.Header.Set("Origin", "http://"+h) }
	}
	for what, c := range map[string]struct {
		edit func(*http.Request)
		want int
	}{
		"another origin":           {set("Origin", "https://evil.example"), 403},
		"another port":             {set("Origin", "http://127.0.0.1:3000"), 403},
		"an opaque origin":         {set("Origin", "null"), 403},
		"no origin":                {set("Origin", ""), 403},
		"a form's type":            {set("Content-Type", "text/plain"), 415},
		"no type":                  {set("Content-Type", ""), 415},
		"no key":                   {set(KeyHeader, ""), 401},
		"a made-up key":            {set(KeyHeader, "1"), 401},
		"marked cross-site":        {set("Sec-Fetch-Site", "cross-site"), 403},
		"marked same-site":         {set("Sec-Fetch-Site", "same-site"), 403},
		"a name that leads here":   {host("evil.example"), 421},
		"that name with the port":  {host("evil.example:" + strings.Split(l.url, ":")[2]), 421},
		"a name that begins right": {host("127.0.0.1.evil.example"), 421},
	} {
		if st, body := b.do("POST", send, msg, c.edit); st != c.want {
			t.Errorf("%s: %d %s", what, st, body)
		}
	}
	for what, c := range map[string]struct {
		edit func(*http.Request)
		want int
	}{
		"reading from a name that leads here": {host("evil.example"), 421},
		"reading from another site":           {set("Sec-Fetch-Site", "cross-site"), 403},
		"reading with the cookie alone":       {set(KeyHeader, ""), 401},
		"reading with the key alone":          {set("Cookie", "x=y"), 200}, // the jar adds the cookie: the control
	} {
		if st, body := b.do("GET", "/v1/sessions", nil, c.edit); st != c.want {
			t.Errorf("%s: %d %s", what, st, body)
		}
	}
	other := l.stranger()
	other.key = b.key
	if st, _ := other.do("GET", "/v1/sessions", nil, nil); st != 401 {
		t.Errorf("the key without the cookie: %d", st)
	}
	own, _ := url.Parse(l.url)
	other.hc.Jar.SetCookies(own, []*http.Cookie{{Name: b.hc.Jar.Cookies(own)[0].Name, Value: "made-up", Path: "/"}})
	if st, _ := other.do("GET", "/v1/sessions", nil, nil); st != 401 {
		t.Errorf("the key with a made-up cookie: %d", st)
	}
	if st, body := b.do("GET", "/", nil, host("evil.example")); st != 421 || strings.Contains(body, "the page") {
		t.Errorf("the page for another name: %d %s", st, body)
	}
	tasks, err := l.api.ListTasks(t.Context(), map[string]string{"session_id": k.SessionID})
	if err != nil || len(tasks) != 1 {
		t.Errorf("a refused message started a turn: %d, %v", len(tasks), err)
	}
	if c := b.hc.Jar.Cookies(own); len(c) != 1 || !strings.HasSuffix(c[0].Name, "_"+own.Port()) {
		t.Errorf("the cookie has no name of its own: %v", c)
	}
	resp := b.open("POST", "/web/sign-out", struct{}{}, nil)
	resp.Body.Close()
	if c := resp.Header.Get("Set-Cookie"); !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "SameSite=Strict") {
		t.Errorf("the cookie: %s", c)
	}
	h := resp.Header
	if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("headers: %v", h)
	}
}

// Port 443 can be said or left out: by the person, and by the proxy.
func TestUsualPortBehindAProxy(t *testing.T) {
	for _, given := range []string{"https://box.example", "https://box.example:443"} {
		r := Reach{Addr: "127.0.0.1:8081", Proxy: given}
		if err := r.Check(); err != nil {
			t.Fatal(err)
		}
		for host, want := range map[string]bool{"box.example": true, "box.example:443": true, "box.example:444": false} {
			req := httptest.NewRequest(http.MethodPost, "/web/sign-in", http.NoBody)
			req.Host = host
			req.Header.Set("Origin", "https://box.example")
			req.Header.Set("Content-Type", "application/json")
			if p := r.guard(req); (p == nil) != want {
				t.Errorf("%s, Host: %s: %v", given, host, p)
			}
		}
	}
}

func TestAnotherPersonOnTheNetwork(t *testing.T) {
	cert := &x509.Certificate{DNSNames: []string{"box.example"}}
	for _, c := range []struct {
		reach Reach
		ok    bool
	}{
		{Reach{Addr: "127.0.0.1:8081"}, true},
		{Reach{Addr: "[::1]:8081"}, true},
		{Reach{Addr: "localhost:8081"}, true},
		{Reach{Addr: "0.0.0.0:8081"}, false},
		{Reach{Addr: ":8081"}, false},
		{Reach{Addr: "192.168.1.5:8081"}, false},
		{Reach{Addr: "box.localhost:8081"}, false},
		{Reach{Addr: "8081"}, false},
		{Reach{Addr: "0.0.0.0:8081", Cert: cert}, true},
		{Reach{Addr: "0.0.0.0:8081", Proxy: "https://box.example"}, true},
		{Reach{Addr: "0.0.0.0:8081", Proxy: "http://box.example"}, false},
		{Reach{Addr: "0.0.0.0:8081", Proxy: "https://box.example/x"}, false},
		{Reach{Addr: "0.0.0.0:8081", Proxy: "yes"}, false},
	} {
		if err := c.reach.Check(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.reach, err)
		}
	}
	for _, c := range []struct {
		reach Reach
		host  string
		want  bool
	}{
		{Reach{Addr: "127.0.0.1:8081"}, "localhost:9000", true}, // a tunnel
		{Reach{Addr: "127.0.0.1:8081"}, "[::1]:8081", true},
		{Reach{Addr: "127.0.0.1:8081"}, "localhost.evil.example", false},
		{Reach{Addr: "127.0.0.1:8081"}, "x@localhost", false},
		{Reach{Addr: "127.0.0.1:8081"}, "", false},
		{Reach{Addr: "0.0.0.0:8081", Cert: cert}, "box.example:8081", true},
		{Reach{Addr: "0.0.0.0:8081", Cert: cert}, "evil.example:8081", false},
		{Reach{Addr: "0.0.0.0:8081", Proxy: "box.example"}, "box.example", true},
		{Reach{Addr: "0.0.0.0:8081", Proxy: "box.example"}, "localhost", false},
	} {
		if got := c.reach.answers(c.host); got != c.want {
			t.Errorf("%+v answers %q: %v", c.reach, c.host, got)
		}
	}
	for _, r := range []Reach{{Cert: cert}, {Proxy: "box.example"}} {
		if s := New(Options{Reach: r}); !s.newCookie("x", 1).Secure {
			t.Errorf("%+v: the cookie goes out in the clear", r)
		}
	}
}

func TestStolenAddress(t *testing.T) {
	l := newLab(t, nil)
	now := time.Now()
	l.devices.now = func() time.Time { return now }
	first, _ := l.devices.NewCode()
	old, _ := l.devices.NewCode()
	raw, err := os.ReadFile(l.devices.path)
	if err != nil || strings.Contains(string(raw), first) {
		t.Fatalf("the file has the code: %v", err)
	}
	if fi, err := os.Stat(l.devices.path); err != nil || fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("others can read the file: %v %v", fi.Mode(), err)
	}
	try := func(b *browser, code string) (int, string) {
		return b.do("POST", "/web/sign-in", map[string]string{"code": code}, nil)
	}
	b := l.stranger()
	st, body := try(b, first)
	if st != 200 {
		t.Fatalf("the first use: %d %s", st, body)
	}
	_, wrong := try(l.stranger(), "WRONG")
	if st, body := try(l.stranger(), first); st != 401 || body != wrong {
		t.Errorf("the second use: %d %s", st, body)
	}
	now = now.Add(codeLife)
	if st, body := try(l.stranger(), old); st != 401 || body != wrong {
		t.Errorf("after five minutes: %d %s", st, body)
	}
	// Neither secret of a session is in the file, and a session ends by itself.
	var in struct{ Key string }
	_ = json.Unmarshal([]byte(body), &in)
	b.key = in.Key
	raw, _ = os.ReadFile(l.devices.path)
	u, _ := url.Parse(l.url)
	if strings.Contains(string(raw), in.Key) || strings.Contains(string(raw), b.hc.Jar.Cookies(u)[0].Value) {
		t.Error("the file has the secrets of a session")
	}
	if st, _ := b.do("GET", "/web/me", nil, nil); st != 200 {
		t.Fatalf("signed in: %d", st)
	}
	now = now.Add(deviceIdle + time.Hour)
	if st, _ := b.do("GET", "/web/me", nil, nil); st != 401 {
		t.Errorf("after a week without use: %d", st)
	}
}

func TestFloodOfTries(t *testing.T) {
	l := newLab(t, nil)
	last := 0
	for range 30 {
		resp := l.stranger().open("POST", "/web/sign-in", map[string]string{"code": "WRONG"}, nil)
		resp.Body.Close()
		if last = resp.StatusCode; last == 429 && resp.Header.Get("Retry-After") == "" {
			t.Error("no Retry-After")
		}
	}
	if last != 429 {
		t.Errorf("the 30th wrong code: %d", last)
	}
	b := l.browser() // the person is not kept out
	if st, body := b.do("POST", "/web/sign-in", map[string]string{"code": strings.Repeat("x", maxBody)}, nil); st != 413 {
		t.Errorf("a large body: %d %s", st, body)
	}
	r := newRate(1)
	for i := range 10_000 {
		r.allow(string(rune(i)))
	}
	if len(r.counts) > 4097 {
		t.Errorf("%d addresses are kept", len(r.counts))
	}
}

// A browser reaches nothing of the daemon but what docs/web.md lists.
func TestNothingElseIsAllowed(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	s := "/v1/sessions/" + k.SessionID
	l.mu.Lock()
	l.seen = nil
	l.mu.Unlock()
	for _, x := range strings.Fields(`POST:/v1/agents/agt_w/tasks POST:/v1/agents GET:/v1/agents GET:/v1/mcp POST:/v1/mcp/x/reconnect GET:/v1/hooks GET:/v1/skills
		GET:/v1/shells/x POST:/v1/shells/x/kill GET:` + s + `/shells PATCH:` + s + ` DELETE:` + s + ` PUT:` + s + `/transcript POST:` + s + `/messages
		POST:` + s + `/rewind GET:` + s + `/diff POST:` + s + `/compact POST:` + s + `/subtasks POST:` + s + `/hooks GET:` + s + `/blocks POST:` + s + `/blocks/x/approve
		POST:` + s + `/workflows PUT:` + s + `/goal POST:/v1/purge GET:/v1/purge POST:/v1/schedules GET:/v1/runtime/info POST:/v1/runtime/handover
		GET:/v1/remote/hosts GET:/v1/remote/hosts/h/v1/sessions POST:/v1/remote/spawn POST:/v1/artifacts GET:/v1/spending POST:/v1/tasks/` + k.ID + `/resume
		POST:/v1/tasks/` + k.ID + `/background GET:/v1/tasks/` + k.ID + `/events GET:/v1 GET:/web POST:/web/devices OPTIONS:/v1/sessions HEAD:/v1/sessions`) {
		method, path, _ := strings.Cut(x, ":")
		var body any
		if method != "GET" && method != "HEAD" {
			body = map[string]any{"input": "x", "permission_mode": "bypassPermissions"}
		}
		if st, out := b.do(method, path, body, nil); st != 403 {
			t.Errorf("%s: %d %s", x, st, out)
		}
	}
	for _, path := range []string{"/v1/tasks/..%2Fagents", "/v1/sessions/%2e%2e", "/v1/tasks/a%2Fresult", "/v1/tasks/a%3Fx=y"} {
		if st, out := b.do("GET", path, nil, nil); st == 200 {
			t.Errorf("%s: %s", path, out)
		}
	}
	for _, path := range []string{"/v1/tasks?slim=false", "/v1/sessions?limit=100000", "/v1/tasks/x?include=metadata", "/v1/tasks?state=RUNNING&state=FAILED", "/v1/approvals?state=approved"} {
		if st, _ := b.do("GET", path, nil, nil); st != 400 {
			t.Errorf("%s: %d", path, st)
		}
	}
	for path, body := range map[string]any{
		"/web/sessions/" + k.SessionID + "/send": map[string]any{"text": "x", "id": "abcdefgh", "execution": map[string]string{"permission_mode": "bypassPermissions"}},
		"/v1/tasks/" + k.ID + "/cancel":          map[string]any{"reason": "exit"},
		"/v1/approvals/x/answer":                 map[string]any{"answers": map[string]string{}, "by": "timeout"},
	} {
		if st, out := b.do("POST", path, body, nil); st != 400 {
			t.Errorf("%s with more fields: %d %s", path, st, out)
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.seen) > 0 {
		t.Errorf("the daemon was asked: %v", l.seen)
	}
}

// What a browser reads has no key, no settings, no system prompt, and nothing
// that the run added to a prompt.
func TestWhatABrowserReads(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello there", core.PermManual, map[string]string{"settings": `{"env":{"A_TOKEN":"s3cret"}}`, "append_system_prompt": "s3cret words", "add_dirs": "/s3cret"}).ID)
	s := "/v1/sessions/" + k.SessionID
	for _, path := range []string{"/", "/web/me", "/v1/sessions", s, s + "/transcript", "/v1/tasks", "/v1/tasks/" + k.ID, "/v1/tasks/" + k.ID + "/events/stream", "/v1/approvals"} {
		st, body := b.do("GET", path, nil, nil)
		if st != 200 {
			t.Errorf("%s: %d %s", path, st, body)
		}
		for _, bad := range []string{controlKey, "s3cret", l.devices.path, "control_socket"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s has %q: %s", path, bad, body)
			}
		}
	}
	var in struct{ Entries []entry }
	b.get(s+"/transcript", &in)
	if len(in.Entries) != 2 || in.Entries[0].Content != "hello there" || in.Entries[1].Content != "fine" {
		t.Errorf("the transcript: %+v", in.Entries)
	}
	for _, e := range []stored{
		{Role: "user", Content: "typed\n\nADDED", Shown: &core.Shown{Text: "typed"}},
		{Role: "user", Content: "ADDED", Shown: &core.Shown{}},
		{Role: "user", Content: "<system-reminder>ADDED"},
		{Role: "system", Content: "ADDED"},
	} {
		if v := viewEntry(&e); strings.Contains(v.Content, "ADDED") {
			t.Errorf("%+v", v)
		}
	}
}

// One computer cannot take every connection.
func TestOneAddressTakesNotEveryPlace(t *testing.T) {
	l := limitConns(nil, maxConns, true).(*limitedListener)
	conn := func(ip string) net.Conn { return addressed{addr: &net.TCPAddr{IP: net.ParseIP(ip), Port: 1}} }
	var leave func()
	n := 0
	for ; ; n++ {
		next := l.enter(conn("192.0.2.1"))
		if next == nil {
			break
		}
		leave = next
	}
	if n != maxAddressConns || l.enter(conn("192.0.2.2")) == nil || l.enter(conn("127.0.0.1")) == nil {
		t.Errorf("%d places for one, and others: %v", n, l.from)
	}
	leave()
	leave()
	if l.enter(conn("192.0.2.1")) == nil || l.enter(conn("192.0.2.1")) != nil {
		t.Error("a place that was given back once is one place")
	}
}

type addressed struct {
	net.Conn
	addr net.Addr
}

func (a addressed) RemoteAddr() net.Addr { return a.addr }
