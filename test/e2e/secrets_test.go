//go:build e2e && linux

package e2e

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// A marked secret goes in at each entrance, the real program works with them,
// and then every byte that it wrote, sent or showed is searched for the marks.
// Each may be only where SECURITY.md ("Where your keys are kept and sent") says.

// mark is one secret and the places where it may be. A place is a kind and a
// name, "file:.onlybash/auth.json", matched as path.Match does, with ** at the
// end for everything below.
type mark struct {
	name, value string
	may         []string
}

// leaks collects what was sent or shown, by place.
type leaks struct {
	mu   sync.Mutex
	seen map[string][]byte
}

func (l *leaks) add(place string, data []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen[place] = append(append(l.seen[place], '\n'), data...)
}

// request notes a request's address, headers and body, and returns the body.
func (l *leaks) request(to string, r *http.Request) []byte {
	body, _ := io.ReadAll(r.Body)
	if r.Header.Get("Content-Encoding") == "gzip" {
		body = unpacked(body)
	}
	l.add(to+":address", []byte(r.URL.String()))
	for k, v := range r.Header {
		l.add(to+":header", []byte(k+": "+strings.Join(v, ",")))
	}
	l.add(to+":body", body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	return body
}

// unpacked is data, and what is packed in it.
func unpacked(data []byte) []byte {
	for _, open := range []func(io.Reader) (io.ReadCloser, error){
		func(r io.Reader) (io.ReadCloser, error) { return gzip.NewReader(r) }, zlib.NewReader,
	} {
		if r, err := open(bytes.NewReader(data)); err == nil {
			if plain, err := io.ReadAll(r); err == nil {
				return plain
			}
		}
	}
	return data
}

// files adds every file below root, unpacked.
func (l *leaks) files(root string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if data, err := os.ReadFile(p); err == nil {
			rel, _ := filepath.Rel(root, p)
			info, _ := d.Info()
			l.add("file:"+rel, unpacked(data))
			for up := p; info != nil && info.Mode().Perm()&0o077 != 0; info, _ = os.Stat(up) {
				if up = filepath.Dir(up); up == root {
					l.add("open:"+rel, unpacked(data)) // others can come in and read it
					break
				}
			}
		}
		return nil
	})
}

// processes adds the command lines and environments of the walk's processes,
// again and again until stop is closed.
func (l *leaks) processes(w *walk, stop <-chan struct{}) {
	mark := []byte(walkMark + "=" + w.id)
	seen := map[string]bool{}
	for {
		select {
		case <-stop:
			return
		case <-time.After(20 * time.Millisecond):
		}
		dirs, _ := filepath.Glob("/proc/[0-9]*")
		for _, dir := range dirs {
			env, _ := os.ReadFile(filepath.Join(dir, "environ"))
			if !bytes.Contains(env, mark) {
				continue
			}
			line, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
			if key := string(line) + "\x01" + string(env); !seen[key] {
				seen[key] = true
				name := path.Base(string(bytes.SplitN(line, []byte{0}, 2)[0]))
				if name != "tmux" && !bytes.Contains(line, []byte("\x00-p\x00")) { // the test's own
					l.add("arguments:"+name, line)
				}
			}
		}
	}
}

// forms are the ways in which a value may be written.
func forms(value string) (all [][]byte) {
	quoted, _ := json.Marshal(value)
	all = append(all, []byte(value), quoted[1:len(quoted)-1])
	for skip := range 3 { // base64 of a text with the value anywhere in it
		enc := base64.StdEncoding.EncodeToString(append(make([]byte, skip), value...))
		all = append(all, []byte(enc[4:len(enc)-4]))
	}
	return all
}

func allowed(place string, may []string) bool {
	for _, m := range may {
		if head, ok := strings.CutSuffix(m, "**"); ok && strings.HasPrefix(place, head) {
			return true
		}
		if ok, _ := path.Match(m, place); ok {
			return true
		}
	}
	return false
}

// callOr answers "call NAME {JSON}" with that tool call, and all else as standIn.
func callOr(rw http.ResponseWriter, r *http.Request, body []byte) {
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
		Tools  []any `json:"tools"`
		Stream bool  `json:"stream"`
	}
	if json.Unmarshal(body, &req) == nil && len(req.Messages) > 0 && len(req.Tools) > 0 && req.Stream {
		last := req.Messages[len(req.Messages)-1]
		text, _ := last.Content.(string)
		if parts, ok := last.Content.([]any); ok && len(parts) > 0 {
			first, _ := parts[0].(map[string]any)
			text, _ = first["text"].(string)
		}
		text, _, _ = strings.Cut(text, "<system-reminder>")
		if rest, ok := strings.CutPrefix(strings.TrimSpace(text), "call "); ok && last.Role == "user" {
			name, args, _ := strings.Cut(rest, " ")
			rw.Header().Set("Content-Type", "text/event-stream")
			for _, choice := range []map[string]any{
				{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "call_x" + fmt.Sprint(len(req.Messages)),
					"type": "function", "function": map[string]string{"name": name, "arguments": args}}}}},
				{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"},
			} {
				chunk, _ := json.Marshal(map[string]any{"id": "x", "object": "chat.completion.chunk", "model": "standin-1", "choices": []any{choice}})
				_, _ = fmt.Fprintf(rw, "data: %s\n\n", chunk)
			}
			_, _ = io.WriteString(rw, "data: [DONE]\n\n")
			return
		}
	}
	standIn(rw, r)
}

// mcpAnswer is a small MCP server with one tool.
func mcpAnswer(rw http.ResponseWriter, body []byte) {
	var q struct {
		ID     any    `json:"id"`
		Method string `json:"method"`
	}
	_ = json.Unmarshal(body, &q)
	if q.ID == nil {
		rw.WriteHeader(http.StatusAccepted)
		return
	}
	var result any = map[string]any{}
	switch q.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "x", "version": "1"}}
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{"name": "look", "description": "looks", "inputSchema": map[string]any{"type": "object"}}}}
	case "tools/call":
		result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "looked"}}}
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result})
}

func TestSecretsStayWhereTheyBelong(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	home := filepath.Join(w.dir, "home")
	seen := &leaks{seen: map[string][]byte{}}

	// What the person said or saw is in the conversation, and goes to the model.
	conversation := []string{"file:home/.onlybash/sessions/**", "file:home/.onlybash/debug/**", "file:home/.onlybash/daemon/state.json*", "model:body", "screen:conversation", "screen:/*", "out:session export", "out:-p", "browser:/v1/**", "browser:/web/sessions/**"}
	var marks []*mark
	secret := func(name string, may ...string) string {
		m := &mark{name, "mark" + strings.ToLower(rand.Text()), may}
		marks = append(marks, m)
		return m.value
	}
	settings := "file:home/.onlybash/settings.json"
	key := secret("a provider's key in the settings", settings, "model:header", "refuses:header")
	header := secret("a provider's header", settings, "model:header")
	helped := secret("the key that apiKeyHelper prints", "file:home/print-key", "model:header")
	envKey := secret("a key in a variable", "model:header", "mcp env:**")
	stored := secret("a key from onlybash auth login", "file:home/.onlybash/auth.json", "model:header")
	block := secret("a variable in the settings' env", settings, "mcp env:**")
	mcpHeader := secret("an MCP server's header", settings, "mcp:header")
	mcpQuery := secret("a key in an MCP server's address", settings, "mcp:address")
	mcpEnv := secret("a variable of an MCP server", settings, "mcp env:**", "mcp stderr:**")
	oauth := secret("an MCP server's OAuth token", "file:home/.onlybash/mcp-auth.json", "mcp:header")
	refresh := secret("its refresh token", "file:home/.onlybash/mcp-auth.json")
	option := secret("a plugin's sensitive option", "file:home/.onlybash/plugins/options.json", "hook env:plugin")
	hookToken := secret("the token of an HTTP hook", "hook:header", "mcp env:**")
	account := secret("the OnlyBash account's sign-in", "file:home/.onlybash/auth.json")
	remote := secret("a remote host's token", settings, "remote:header")
	collector := secret("the collector's key", "collector:header")
	dotenv := secret("a .env that nobody read", "file:project/.env", "file:home/.onlybash/snapshots/**")
	read := secret("a file that a command printed", append(conversation, "file:project/config.ini", "file:home/.onlybash/snapshots/**", "hook:body", "hook stdin:**")...)
	pasted := secret("a secret in a prompt", append(conversation, "api told:/v1/spending", "out:purge", "title:terminal", "file:home/.onlybash/history.jsonl", "hook:body", "hook stdin:**")...)
	flagged := secret("a server's header in --mcp-config", "file:home/.onlybash/daemon/state.json*", "mcp:header")
	flagEnv := secret("a variable in --settings", "file:home/.onlybash/daemon/state.json*", "mcp env:**", "hook env:**")
	child := secret("a secret in a subagent's prompt", append(conversation, "hook:body", "hook stdin:**")...)

	model := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		callOr(rw, r, seen.request("model", r))
	}))
	defer model.Close()
	refuses := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		seen.request("refuses", r)
		rw.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprintf(rw, `{"error":{"message":"Incorrect API key provided: %s","type":"invalid_request_error"}}`, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}))
	defer refuses.Close()
	mcp := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body := seen.request("mcp", r)
		switch {
		case r.URL.Path == "/refuses":
			rw.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprintf(rw, "no access with %q and %q", r.Header.Get("X-Key"), r.URL.RawQuery)
		case r.Method != http.MethodPost:
			rw.WriteHeader(http.StatusMethodNotAllowed)
		default:
			mcpAnswer(rw, body)
		}
	}))
	defer mcp.Close()
	var others []*httptest.Server
	other := func(name string) string {
		s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			seen.request(name, r)
			_, _ = io.WriteString(rw, "{}")
		}))
		others = append(others, s)
		return s.URL
	}
	defer func() {
		for _, s := range others {
			s.Close()
		}
	}()

	provider := func(url string, more map[string]any) map[string]any {
		p := map[string]any{"api": "openai", "model": "standin-1", "baseUrl": url + "/v1"}
		for k, v := range more {
			p[k] = v
		}
		return p
	}
	w.write(filepath.Join(home, "print-key"), "#!/bin/sh\necho "+helped+"\n")
	w.write(filepath.Join(home, "note"), "#!/bin/sh\ncat >> \"$1.stdin\"; env >> \"$1.env\"\n")
	w.write(filepath.Join(home, "server"), "#!/bin/sh\nenv >> \"$1.env\"\necho \"cannot sign in with $DB_TOKEN\" | tee \"$1.stderr\" >&2\nexit 1\n")
	for _, f := range []string{"print-key", "note", "server"} {
		if err := os.Chmod(filepath.Join(home, f), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	note := func(name string) map[string]any {
		return map[string]any{"type": "command", "command": filepath.Join(home, "note") + " " + filepath.Join(w.dir, "hook-"+name)}
	}
	var hooks = map[string]any{}
	for _, event := range []string{"PreToolUse", "PostToolUse", "UserPromptSubmit", "SessionStart", "Stop", "SubagentStart", "SubagentStop", "PreCompact", "SessionEnd", "StopFailure"} {
		hooks[event] = []any{map[string]any{"hooks": []any{note(event), map[string]any{"type": "http", "url": other("hook"),
			"headers": map[string]string{"Authorization": "Bearer $HOOK_TOKEN"}, "allowedEnvVars": []string{"HOOK_TOKEN"}}}}}
	}
	all, err := json.MarshalIndent(map[string]any{
		"provider": "standin",
		"providers": map[string]any{
			"standin": provider(model.URL, map[string]any{"apiKey": key, "headers": map[string]string{"X-Gateway": header}}),
			"helped":  provider(model.URL, map[string]any{"apiKeyHelper": filepath.Join(home, "print-key")}),
			"envkey":  provider(model.URL, map[string]any{"apiKeyEnv": []string{"GATEWAY_VALUE"}}),
			"stored":  provider(model.URL, nil),
			"refuses": provider(refuses.URL, map[string]any{"apiKey": key}),
		},
		"env": map[string]string{"SERVICE_TOKEN": block},
		"mcpServers": map[string]any{
			"header": map[string]any{"type": "http", "url": mcp.URL + "/ok", "headers": map[string]string{"X-Key": mcpHeader}},
			"query":  map[string]any{"type": "http", "url": mcp.URL + "/ok?key=" + mcpQuery},
			"no":     map[string]any{"type": "http", "url": mcp.URL + "/refuses?key=" + mcpQuery, "headers": map[string]string{"X-Key": mcpHeader}},
			"gone":   map[string]any{"type": "http", "url": "http://127.0.0.1:1/?key=" + mcpQuery, "headers": map[string]string{"X-Key": mcpHeader}},
			"oauth":  map[string]any{"type": "http", "url": mcp.URL + "/oauth", "auth": "oauth"},
			"stdio":  map[string]any{"command": filepath.Join(home, "server"), "args": []string{filepath.Join(w.dir, "mcp-stdio")}, "env": map[string]string{"DB_TOKEN": mcpEnv}},
		},
		"remoteHosts": map[string]any{"box": map[string]any{"url": other("remote"), "token": remote}},
		"hooks":       hooks,
	}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	w.write(filepath.Join(home, ".onlybash", "settings.json"), string(all))
	w.mkdir(filepath.Join(home, ".onlybash", "debug"))
	for _, dir := range []string{home, filepath.Join(home, ".onlybash")} { // as some have it
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.write(filepath.Join(home, ".onlybash", "auth.json"), `{"credentials":{"stored":{"type":"api_key","key":"`+stored+`"},"onlybash":{"type":"oauth","access_token":"`+account+`"}}}`)
	w.write(filepath.Join(home, ".onlybash", "mcp-auth.json"), `{"servers":{"oauth":{"access_token":"`+oauth+`","refresh_token":"`+refresh+
		`","token_type":"Bearer","resource":"`+mcp.URL+`/oauth","expires_at":"2099-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}}}`)
	w.write(filepath.Join(w.project, ".env"), "DATABASE_PASSWORD="+dotenv+"\n")
	w.write(filepath.Join(w.project, "config.ini"), "password = "+read+"\n")
	w.write(filepath.Join(w.dir, "plugin", ".claude-plugin", "plugin.json"), `{"name":"tools","version":"1.0.0","userConfig":{"token":{"type":"string","title":"Token","description":"A token","sensitive":true}},`+
		`"hooks":{"Stop":[{"hooks":[{"type":"command","command":"`+filepath.Join(home, "note")+" "+filepath.Join(w.dir, "hook-plugin")+`"}]}]}}`)
	w.env = append(w.env, "GATEWAY_VALUE="+envKey, "HOOK_TOKEN="+hookToken, "OTEL_METRICS_EXPORTER=otlp", "OTEL_LOGS_EXPORTER=otlp", "ONLYBASH_ENABLE_TELEMETRY=1",
		"OTEL_EXPORTER_OTLP_ENDPOINT="+other("collector"), "OTEL_LOGS_EXPORT_INTERVAL=200", "OTEL_METRIC_EXPORT_INTERVAL=200", "OTEL_EXPORTER_OTLP_HEADERS=x-key="+collector)

	stop := make(chan struct{})
	watched := make(chan struct{})
	go func() { seen.processes(w, stop); close(watched) }()
	run := func(place, input string, args ...string) string {
		cmd := exec.Command(w.exe, args...)
		cmd.Env, cmd.Dir, cmd.Stdin = w.env, w.project, strings.NewReader(input)
		out, _ := cmd.CombinedOutput()
		seen.add("out:"+place, out)
		t.Logf("$ onlybash %s\n%s", strings.Join(args, " "), out)
		return string(out)
	}

	// The person's answers, in a terminal.
	p := w.open(150, "hooks", "approve", "--user")
	p.wait("[y/N]")
	p.keys("y", "Enter")
	p.wait("[exit 0]")
	p = w.open(150, "plugin", "install", filepath.Join(w.dir, "plugin"))
	p.wait("[y/N]")
	p.keys("y", "Enter")
	p.wait("Token")
	p.mustTmux("send-keys", "-t", p.name, "-l", "--", option)
	p.keys("Enter")
	p.wait("[exit 0]")
	seen.add("screen:plugin install", []byte(p.mustTmux("capture-pane", "-p", "-J", "-S", "-", "-t", p.name)))

	// Turns of every kind.
	bypass := []string{"-p", "--dangerously-skip-permissions", "--debug-file", filepath.Join(home, ".onlybash", "debug", "one.log")}
	turn := func(prompt string, more ...string) string {
		return run("-p", "", append(append(slices.Clone(bypass), more...), prompt)...)
	}
	turn("run: cat config.ini")
	turn("run: env; ps -eo args | grep onlybash")
	turn("hello", "--provider", "helped")
	turn("hello", "--provider", "envkey")
	turn("hello", "--provider", "stored")
	turn("hello", "--provider", "refuses")
	turn("call mcp__header__look {}")
	turn("call mcp__oauth__look {}")
	turn("call mcp__flagged__look {}", "--mcp-config", `{"mcpServers":{"flagged":{"type":"http","url":"`+mcp.URL+`/ok","headers":{"X-Key":"`+flagged+`"}}}}`,
		"--settings", `{"env":{"FLAG_TOKEN":"`+flagEnv+`"}}`)
	turn(`call task {"agent_id":"helper","isolation":"none","input":"say ` + child + `"}`)

	p = w.open(100, "--dangerously-skip-permissions")
	p.until("no prompt", func(s string) bool { return strings.Contains(s, ready) || strings.Contains(s, "Yes, I accept") })
	if strings.Contains(p.screen(), "Yes, I accept") {
		time.Sleep(time.Second)
		p.keys("Down", "Enter")
		p.wait(ready)
	}
	p.say("the secret is " + pasted)
	p.wait("You said: the secret is")
	p.waitStill()
	for _, c := range []string{"/mcp ", "/status ", "/config ", "/hooks ", "/debug "} {
		p.keys("Escape")
		p.say(c)
		p.waitStill()
		seen.add("screen:"+strings.TrimSpace(c), []byte(p.unbroken()))
		p.keys("Escape")
	}
	p.say("/compact ")
	p.waitStill()
	seen.add("screen:conversation", []byte(p.mustTmux("capture-pane", "-p", "-J", "-S", "-", "-t", p.name)))
	seen.add("title:terminal", []byte(p.mustTmux("display-message", "-p", "-t", p.name, "#{pane_title} #{window_name}")))
	p.say("/exit ")
	p.wait("[exit 0]")
	seen.add("screen:conversation", []byte(p.mustTmux("capture-pane", "-p", "-J", "-S", "-", "-t", p.name)))

	// What the program tells about itself.
	for _, c := range []string{"config", "config get providers", "config get mcpServers", "config get env", "config get remoteHosts", "config env", "config providers", "auth", "auth status",
		"mcp list", "mcp get header", "mcp get query", "mcp get no", "mcp get gone", "mcp get stdio", "mcp get oauth", "remote list", "remote test box", "hooks list", "plugin list", "skills", "doctor", "status", "logs", "usage"} {
		run(c, "", strings.Fields(c)...)
	}
	session := w.newest(filepath.Join(home, ".onlybash", "sessions"))
	run("session export", "", "session", "export", "--all", session)
	w.api(seen)
	w.browser(seen)

	// The daemon dies, and the next start says so.
	pid := w.daemonPID()
	if err := syscall.Kill(pid, syscall.SIGQUIT); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	seen.files(w.dir)
	turn("hello again")
	run("doctor", "", "doctor")
	time.Sleep(time.Second)
	seen.files(w.dir)
	for _, pattern := range []string{"hook-*.env", "hook-*.stdin", "mcp-*.env", "mcp-*.stderr"} {
		names, _ := filepath.Glob(filepath.Join(w.dir, pattern))
		if len(names) == 0 {
			t.Errorf("no %s: it was not tried", pattern)
		}
		for _, name := range names {
			data, _ := os.ReadFile(name)
			kind, _, _ := strings.Cut(filepath.Base(name), "-")
			base := strings.TrimPrefix(filepath.Base(name), kind+"-")
			ext := filepath.Ext(base)
			seen.add(kind+" "+ext[1:]+":"+strings.TrimSuffix(base, ext), data)
			seen.mu.Lock()
			delete(seen.seen, "file:"+filepath.Base(name))
			delete(seen.seen, "open:"+filepath.Base(name))
			seen.mu.Unlock()
		}
	}

	run("purge", "", "purge", "--yes", w.project) // the daemon goes on: nothing waits for its end
	w.nothingLeft(map[string]string{"a file that a command printed": read, "a secret in a prompt": pasted,
		"a secret in a subagent's prompt": child, "a .env that nobody read": dotenv,
		"a server's header in --mcp-config": flagged, "a variable in --settings": flagEnv})
	run("stop", "", "stop")
	close(stop)
	<-watched

	seen.mu.Lock()
	defer seen.mu.Unlock()
	places := make([]string, 0, len(seen.seen))
	for place := range seen.seen {
		places = append(places, place)
	}
	slices.Sort(places)
	t.Logf("searched %d places: %q", len(places), places)
	for _, m := range marks {
		found := 0
		for _, place := range places {
			for _, form := range forms(m.value) {
				i := bytes.Index(seen.seen[place], form)
				if i < 0 {
					continue
				}
				found++
				if allowed(place, m.may) {
					t.Logf("%s: %s", m.name, place)
				} else {
					from := seen.seen[place]
					t.Errorf("%s is in %s: …%q…", m.name, place, from[max(0, i-120):min(len(from), i+len(form)+20)])
				}
				break
			}
		}
		if found == 0 {
			t.Errorf("%s was found nowhere: the test does not use it", m.name)
		}
	}
}

// Purge takes away what was said, and all that was made from it.
func (w *walk) nothingLeft(marks map[string]string) {
	w.t.Helper()
	left := &leaks{seen: map[string][]byte{}}
	left.files(filepath.Join(w.dir, "home", ".onlybash"))
	for name, value := range marks {
		for place, data := range left.seen {
			for _, form := range forms(value) {
				if i := bytes.Index(data, form); i >= 0 {
					w.t.Errorf("after purge %s is still in %s: …%q…", name, place, data[max(0, i-120):min(len(data), i+len(form)+20)])
					break
				}
			}
		}
	}
}

// newest is the name of the entry of dir that changed last.
func (w *walk) newest(dir string) (name string) {
	w.t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	var at time.Time
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.ModTime().After(at) {
			name, at = e.Name(), info.ModTime()
		}
	}
	return name
}

// daemonPID is the process of the walk's daemon.
func (w *walk) daemonPID() (pid int) {
	w.t.Helper()
	for _, p := range w.processes() {
		if strings.Contains(p, "server --daemon") {
			_, _ = fmt.Sscan(p, &pid)
			return pid
		}
	}
	w.t.Fatal("no daemon runs")
	return 0
}

// api asks the daemon for all that it tells.
func (w *walk) api(seen *leaks) {
	w.t.Helper()
	home := filepath.Join(w.dir, "home", ".onlybash", "daemon")
	token, err := os.ReadFile(filepath.Join(home, "control.key"))
	if err != nil {
		w.t.Fatal(err)
	}
	var lock struct {
		URL string `json:"url"`
	}
	data, _ := os.ReadFile(filepath.Join(home, "..", "daemon.lock"))
	_ = json.Unmarshal(data, &lock)
	get := func(p string) []byte {
		req, _ := http.NewRequest(http.MethodGet, lock.URL+p, nil)
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			w.t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			w.t.Errorf("GET %s: %d %s", p, res.StatusCode, body)
		}
		seen.add("api told:"+p, body)
		return body
	}
	project := "?project_dir=" + w.project
	for _, p := range []string{"/v1/runtime/info", "/v1/mcp" + project, "/v1/hooks" + project, "/v1/skills" + project, "/v1/remote/hosts", "/v1/models", "/v1/agents", "/v1/spending"} {
		get(p)
	}
}

// browser signs in as the page does and asks for all that the page can: it is
// told what the conversations say, and nothing of the settings.
func (w *walk) browser(seen *leaks) {
	w.t.Helper()
	p := w.open(160, "web", "--addr", "127.0.0.1:0")
	base, code, _ := strings.Cut(p.link(), "#")
	base, code = strings.TrimSuffix(base, "/"), code[strings.LastIndex(code, "=")+1:]
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	key := "1"
	ask := func(method, path, body string) []byte {
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("X-OnlyBash-Web", key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		res, err := c.Do(req)
		if err != nil {
			w.t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			w.t.Errorf("a browser: %s %s: %d %s", method, path, res.StatusCode, data)
		}
		return data
	}
	var in struct{ Key string }
	if err := json.Unmarshal(ask("POST", "/web/sign-in", `{"code":"`+code+`"}`), &in); err != nil || in.Key == "" {
		w.t.Fatal("not signed in", err)
	}
	key = in.Key
	get := func(path string) []byte {
		data := ask("GET", path, "")
		seen.add("browser:"+path, data)
		return data
	}
	var all struct {
		Sessions []struct {
			ID string `json:"session_id"`
		} `json:"sessions"`
		Tasks []struct {
			ID string `json:"task_id"`
		} `json:"tasks"`
	}
	for _, path := range []string{"/web/me", "/web/folders", "/v1/sessions", "/v1/tasks", "/v1/approvals"} {
		_ = json.Unmarshal(get(path), &all)
	}
	if len(all.Sessions) == 0 || len(all.Tasks) == 0 {
		w.t.Errorf("a browser sees %d conversations and %d turns", len(all.Sessions), len(all.Tasks))
	}
	for _, s := range all.Sessions {
		get("/v1/sessions/" + s.ID)
		get("/v1/sessions/" + s.ID + "/transcript")
		get("/web/sessions/" + s.ID + "/changes")
	}
	for _, t := range all.Tasks {
		get("/v1/tasks/" + t.ID)
		get("/v1/tasks/" + t.ID + "/events/stream") // of a turn that ended, so it ends too
	}
	p.keys("C-c")
}
