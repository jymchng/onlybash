package hooks

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

// httpHook is a settings document with one http hook on bash calls.
func httpHook(url, more string) string {
	return `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"http","url":"` + url + `"` + more + `}]}]}}`
}

// got is what a test server was sent.
type got struct {
	mu   sync.Mutex
	body map[string]any
	head http.Header
	n    int
}

func (g *got) count() int { g.mu.Lock(); defer g.mu.Unlock(); return g.n }

func (g *got) server(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.body, g.head, g.n = map[string]any{}, r.Header, g.n+1
		_ = json.Unmarshal(data, &g.body)
		g.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func says(status int, text string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); _, _ = io.WriteString(w, text) }
}

// Card #404: an http hook gets the event as JSON, and its answer counts as a
// command's does. A header holds only the variables that the hook names.
func TestHTTPHook(t *testing.T) {
	w := newWorld(t)
	t.Setenv("HOOK_TOKEN", "t0ken")
	t.Setenv("OTHER_SECRET", "no")
	var g got
	url := g.server(t, says(200, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"not today"}}`))
	r := w.ready(httpHook(url+"/check", `,"headers":{"Authorization":"Bearer $HOOK_TOKEN","X-B":"a${OTHER_SECRET}b"},"allowedEnvVars":["HOOK_TOKEN"]`))
	var l log
	out := r.Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit)
	if out.Decision != Block || out.Reason != "not today" || l.outcome() != "block" {
		t.Fatalf("%+v %s", out, l.outcome())
	}
	if g.body["tool_name"] != "Bash" || g.head.Get("Authorization") != "Bearer t0ken" || g.head.Get("X-B") != "ab" || g.head.Get("Content-Type") != "application/json" {
		t.Errorf("sent %v %v", g.body, g.head)
	}
	src := w.source(config.ScopeProject)
	text := strings.Join(Describe(src), "\n")
	for _, want := range []string{url + "/check", "Authorization, X-B", "$HOOK_TOKEN"} {
		if !strings.Contains(text, want) {
			t.Errorf("the approval does not say %s:\n%s", want, text)
		}
	}
	if data, _ := json.Marshal(src); strings.Contains(string(data)+text, "Bearer") {
		t.Errorf("a header's value is shown: %s", data)
	}
}

// What goes wrong is said, and refuses the call with onFailure.
func TestHTTPHookFails(t *testing.T) {
	var other, g got
	away := httptest.NewServer(nil)
	away.Close()
	elsewhere := other.server(t, says(200, `{}`))
	for name, c := range map[string]struct {
		url, want string
	}{
		"away":     {away.URL, "refused"},
		"status":   {g.server(t, says(500, "")), "500"},
		"redirect": {g.server(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere, 307) }), "redirects are not followed"},
		"text":     {g.server(t, says(200, "fine")), "not a JSON object"},
		"json":     {g.server(t, says(200, `{"decision":7}`)), "cannot be used"},
		"slow": {g.server(t, func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}), "time limit"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, block := range []bool{false, true} {
				w := newWorld(t)
				more := `,"timeout":0.2`
				if name != "slow" {
					more = `,"timeout":20`
				}
				if block {
					more += `,"onFailure":"block"`
				}
				var l log
				out := w.ready(httpHook(c.url, more)).Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit)
				if (out.Decision == Block) != block {
					t.Errorf("block %t: %+v", block, out)
				}
				msg, _ := l.events[len(l.events)-1]["message"].(string)
				if !strings.HasPrefix(msg, c.url) || name != "away" && !strings.Contains(msg, c.want) {
					t.Errorf("said %q", msg)
				}
			}
		})
	}
	if other.count() != 0 {
		t.Error("a redirect was followed")
	}
}

func TestHTTPHookEmptyAnswer(t *testing.T) {
	w := newWorld(t)
	var g got
	var l log
	out := w.ready(httpHook(g.server(t, says(204, "")), "")).Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit)
	if out.Decision != None || l.outcome() != "ok" || g.count() != 1 {
		t.Fatalf("%+v %s", out, l.outcome())
	}
}

// allowedHttpHookUrls and httpHookAllowedEnvVars hold. A project's file can
// limit, and cannot add to what the person allows.
func TestHTTPHookLimits(t *testing.T) {
	const url = "https://hooks.example.com/a"
	for name, c := range map[string]struct {
		user, project, managed string
		runs                   bool
		vars                   []string
	}{
		"none":              {runs: true, vars: []string{"A", "B"}},
		"user allows":       {user: `"allowedHttpHookUrls":["https://hooks.example.com/*"],"httpHookAllowedEnvVars":["B","C"]`, runs: true, vars: []string{"B"}},
		"user does not":     {user: `"allowedHttpHookUrls":["https://other.example/*"]`, vars: []string{"A", "B"}},
		"empty":             {user: `"allowedHttpHookUrls":[],"httpHookAllowedEnvVars":[]`},
		"unreadable":        {user: `"allowedHttpHookUrls":"*"`, vars: []string{"A", "B"}},
		"project limits":    {project: `"allowedHttpHookUrls":[]`, vars: []string{"A", "B"}},
		"project adds":      {user: `"allowedHttpHookUrls":[]`, project: `"allowedHttpHookUrls":["*"]`, vars: []string{"A", "B"}},
		"managed limits":    {managed: `"allowedHttpHookUrls":["https://corp.example/*"]`, vars: []string{"A", "B"}},
		"managed and user":  {managed: `"allowedHttpHookUrls":["https://corp.example/*"]`, user: `"allowedHttpHookUrls":["https://hooks.example.com/a"]`, runs: true, vars: []string{"A", "B"}},
		"broken user file":  {user: `"x`},
		"other source only": {user: `"allowedHttpHookUrls":[]`, vars: []string{"A", "B"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			body := httpHook(url, `,"headers":{"X":"$A$B"},"allowedEnvVars":["A","B"]`)
			if c.project != "" {
				body = strings.TrimSuffix(body, "}") + "," + c.project + "}"
			}
			w.write(".onlybash/settings.json", body)
			if c.user != "" {
				w.write(config.SettingsPath(), "{"+c.user+"}")
			}
			if c.managed != "" {
				w.write(config.ManagedSettingsPath(), "{"+c.managed+"}")
			}
			var sources []string
			if name == "other source only" {
				sources = []string{config.SourceProject}
			}
			for _, src := range Load(w.project, sources).Sources {
				if src.Scope != config.ScopeProject {
					continue
				}
				h := src.Handlers[0]
				if (h.State == "") != c.runs || !slices.Equal(h.EnvVars, c.vars) {
					t.Errorf("%+v", h)
				}
				return
			}
			t.Error("no project hooks")
		})
	}
}

func TestURLMatches(t *testing.T) {
	for _, c := range []struct {
		pattern, url string
		want         bool
	}{
		{"https://hooks.example.com/*", "https://HOOKS.example.com./x/y?z=1", true},
		{"https://hooks.example.com/*", "https://hooks.example.com", true},
		{"https://hooks.example.com/*", "https://hooks.example.com:443/x", true},
		{"https://hooks.example.com/*", "https://hooks.example.com:8443/x", false},
		{"https://hooks.example.com/*", "http://hooks.example.com/x", false},
		{"https://hooks.example.com/*", "https://hooks.example.com.evil.example/x", false},
		{"https://*.example.com/*", "https://evil.test/x.example.com/y", false},
		{"https://*.example.com/*", "https://a.example.com/y", true},
		{"https://a.example/in/*", "https://a.example/in/../out", false},
		{"https://a.example/in/*", "https://a.example/in/%2e%2e/out", false},
		{"https://a.example/in/*", "https://a.example/in/x", true},
		{"http://localhost:*", "http://localhost:8080/x", true},
		{"http://localhost:*", "http://localhost/x", true},
		{"http://localhost:*", "http://localhost.evil.example/x", false},
		{"http://[::1]:8080/*", "http://[::1]:8080/x", true},
		{"*", "http://a/x", true},
		{"a.example", "http://a.example/", false},
	} {
		if got := urlMatches(c.pattern, c.url); got != c.want {
			t.Errorf("%s for %s: %t", c.pattern, c.url, got)
		}
	}
}

func TestHTTPHookFields(t *testing.T) {
	for fields, state := range map[string]string{
		`"type":"http","url":"https://a.example/x"`: "",
		`"type":"http"`: StateInvalid,
		`"type":"http","url":"file:///etc/passwd"`:                    StateInvalid,
		`"type":"http","url":"https://me:pw@a.example/"`:              StateInvalid,
		`"type":"http","url":"https://a.example/","headers":[1]`:      StateInvalid,
		`"type":"http","url":"https://a.example/","async":true`:       StateUnsupported,
		`"type":"command","command":"x","async":true`:                 "",
		`"type":"command","command":"x","asyncRewake":true`:           "",
		`"type":"http","url":"https://a.example/","asyncRewake":true`: StateUnsupported,
		`"type":"prompt","prompt":"x"`:                                "",
		`"type":"prompt"`:                                             StateInvalid,
		`"type":"prompt","prompt":"x","async":true`:                   StateUnsupported,
		`"type":"agent","prompt":"x"`:                                 "",
		`"type":"agent"`:                                              StateInvalid,
		`"type":"mcp_tool","server":"x"`:                              StateInvalid,
		`"type":"mcp_tool","server":"x","tool":"y"`:                   "",
		`"type":"mcp_tool","server":"x","tool":"y","input":[1]`:       StateInvalid,
		`"type":"other","command":"x"`:                                StateUnsupported,
	} {
		if h := parseHandler(PreToolUse, "", nil, []byte("{"+fields+"}")); h.State != state || state != "" && h.Problem == "" {
			t.Errorf("%s: %q %s", fields, h.State, h.Problem)
		}
	}
}

// An approval from before OnlyBash ran http and async hooks does not cover
// them, and the file's other hooks go on.
func TestOlderApprovalDoesNotCoverNewKinds(t *testing.T) {
	for kind, fields := range map[string]string{"http": `"type":"http","url":"http://127.0.0.1:1/"`, "async": `"type":"command","command":"true","async":true`,
		"mcp_tool": `"type":"mcp_tool","server":"s","tool":"t"`, "prompt": `"type":"prompt","prompt":"x"`, "agent": `"type":"agent","prompt":"x"`, "asyncRewake": `"type":"command","command":"true","asyncRewake":true`} {
		t.Run(kind, func(t *testing.T) {
			w := newWorld(t)
			hooks := `{"PreToolUse":[{"hooks":[{"type":"command","command":"true"},{` + fields + `}]}]}`
			w.write(".onlybash/settings.json", `{"hooks":`+hooks+`}`)
			src := w.source(config.ScopeProject)
			canon, err := canonical(json.RawMessage(hooks))
			if err != nil {
				t.Fatal(err)
			}
			src.Hash = contentHash(1, src.File, canon)
			if err := Decide(src, Approved); err != nil {
				t.Fatal(err)
			}
			src = w.source(config.ScopeProject)
			if src.Status != StatusApproved || src.Handlers[0].State != "" || src.Handlers[1].State != StateUnapproved || src.PendingHooks() != 1 {
				t.Fatalf("%+v", src)
			}
			w.approve(config.ScopeProject)
			if src = w.source(config.ScopeProject); src.PendingHooks() != 0 || src.Handlers[1].State != "" {
				t.Fatalf("%+v", src)
			}
		})
	}
}

// So it is with a plugin: approved before, its http hooks wait until the
// person reads it again with plugin update.
func TestOlderPluginApprovalDoesNotCoverHTTP(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	w.plugin("guard", httpHook("http://127.0.0.1:1/", ""), config.PluginScopeUser)
	if h := Load(w.project, nil).Sources[0].Handlers[0]; h.State != "" {
		t.Fatalf("%+v", h)
	}
	path := filepath.Join(config.PluginStore().Root, "installed.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	_ = json.Unmarshal(data, &st)
	delete(st["plugins"].(map[string]any)[guardID].(map[string]any), "hook_version")
	data, _ = json.Marshal(st)
	w.write(path, string(data))
	if h := Load(w.project, nil).Sources[0].Handlers[0]; h.State != StateUnapproved || !strings.Contains(h.Problem, "onlybash plugin update "+guardID) {
		t.Fatalf("%+v", h)
	}
	g, err := config.PluginStore().PrepareUpdate(context.Background(), guardID)
	if err != nil || g.Unchanged || !strings.Contains(strings.Join(g.Text(), "\n"), "http://127.0.0.1:1/") {
		t.Fatalf("%+v %v", g, err)
	}
	if err := config.UpdatePlugin(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	if h := Load(w.project, nil).Sources[0].Handlers[0]; h.State != "" {
		t.Fatalf("%+v", h)
	}
}

// An async hook is started and not waited for; what it says and how it ends
// count for nothing.
func TestAsyncHook(t *testing.T) {
	w := newWorld(t)
	done, hold := filepath.Join(w.home, "done"), filepath.Join(w.home, "hold")
	r := w.ready(hook(PreToolUse, "Bash", command(`while [ ! -e '`+hold+`' ]; do sleep 0.05; done; cat > '`+done+`'; echo no >&2; exit 2`)+`,"async":true,"timeout":20,"onFailure":"block"`))
	ctx, cancel := context.WithCancel(context.Background())
	var l log
	out := r.Run(ctx, bashRequest(PreToolUse, "ls"), l.emit)
	cancel() // the turn is over
	if out.Decision != None || l.outcome() != "async" || exists(done) {
		t.Fatalf("%+v %s", out, l.outcome())
	}
	w.write(hold, "")
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if data, _ := os.ReadFile(done); strings.Contains(string(data), "PreToolUse") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the hook did not go on")
		}
	}
}

// The value of a header's variable is in nothing that is said or recorded,
// also when the server repeats it.
func TestHTTPHookKeepsHeaderValues(t *testing.T) {
	const secret = `t0ken"-value`
	t.Setenv("HOOK_TOKEN", secret)
	quoted, _ := json.Marshal("got " + secret)
	raw := func(status, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			c, _, _ := http.NewResponseController(w).Hijack()
			_, _ = c.Write([]byte(status + "\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\nConnection: close\r\n\r\n" + body))
			_ = c.Close()
		}
	}
	for name, h := range map[string]http.HandlerFunc{
		"answer":    raw("HTTP/1.1 200 OK", `{"systemMessage":`+string(quoted)+`,"decision":"block","reason":`+string(quoted)+`}`),
		"status":    raw("HTTP/1.1 400 "+secret, ""),
		"redirect":  raw("HTTP/1.1 302 "+secret, ""),
		"malformed": raw(secret, ""),
	} {
		t.Run(name, func(t *testing.T) {
			var g got
			w := newWorld(t)
			var l log
			out := w.ready(httpHook(g.server(t, h), `,"timeout":20,"onFailure":"block","headers":{"Authorization":"Bearer $HOOK_TOKEN"},"allowedEnvVars":["HOOK_TOKEN"]`)).
				Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit)
			said, _ := json.Marshal([]any{out, l.events})
			if out.Decision != Block || strings.Contains(string(said), "t0ken") || strings.Contains(out.Reason, "t0ken") {
				t.Errorf("%+v %s", out, said)
			}
		})
	}
}

// An async hook ends with its conversation, and with the daemon.
func TestAsyncHookEnds(t *testing.T) {
	w := newWorld(t)
	r := w.ready(hook(PreToolUse, "Bash", command(`echo > "$HOME/started"; sleep 30; echo > "$HOME/done"`)+`,"async":true`))
	r.Session = "mine"
	var l log
	start := func() {
		_ = os.Remove(filepath.Join(w.home, "started"))
		r.Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit)
		for deadline := time.Now().Add(10 * time.Second); !exists(filepath.Join(w.home, "started")); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("it did not start")
			}
		}
	}
	left := func() int {
		r.Async.mu.Lock()
		defer r.Async.mu.Unlock()
		return len(r.Async.runs)
	}
	start()
	r.Async.End("another")
	time.Sleep(100 * time.Millisecond)
	if left() != 1 {
		t.Fatal("another conversation's end stopped it")
	}
	r.Async.End("mine")
	for deadline := time.Now().Add(10 * time.Second); left() > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it goes on after its conversation")
		}
	}
	start()
	r.Async.Close()
	r.Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit)
	if left() != 0 || exists(filepath.Join(w.home, "done")) {
		t.Error("it goes on after the daemon")
	}
}
