package mcp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// modernServer is a strict server of revision 2026-07-28, over both transports.
type modernServer struct {
	mu       sync.Mutex
	writing  sync.Mutex
	wrong    []string
	listens  int
	changed  bool
	announce func(string) // on the open subscription
}

type modernRequest struct {
	ID     json.RawMessage
	Method string
	Params struct {
		Name, URI      string
		Arguments      map[string]any
		InputResponses map[string]json.RawMessage
		RequestState   json.RawMessage
		Notifications  map[string]bool
		Meta           map[string]json.RawMessage `json:"_meta"`
	}
}

func (s *modernServer) fault(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrong = append(s.wrong, fmt.Sprintf(format, args...))
}

const modernTool = `{"name":"où","inputSchema":{"type":"object","properties":{
	"region":{"type":"string","x-mcp-header":"Region"},
	"in":{"type":"object","properties":{"n":{"type":"integer","x-mcp-header":"N"},"x-mcp-header":{"type":"string"}}},
	"left":{"type":"boolean","x-mcp-header":"Left"}}}}`

// answer gives the result or error of a request as JSON, "" for a subscription
// that stays open.
func (s *modernServer) answer(req *modernRequest) string {
	var version string
	_ = json.Unmarshal(req.Params.Meta[metaPrefix+"protocolVersion"], &version)
	if version != modernVersion || req.Params.Meta[metaPrefix+"clientCapabilities"] == nil {
		return `"error":{"code":-32022,"message":"Unsupported protocol version","data":{"supported":["2026-07-28"]}}`
	}
	switch req.Method {
	case "server/discover":
		return `"result":{"resultType":"complete","supportedVersions":["2027-01-01","2026-07-28"],"instructions":"Use it.",
			"capabilities":{"tools":{"listChanged":true},"resources":{},"prompts":{"listChanged":false}},
			"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"modern","version":"7"}}}`
	case "tools/list":
		s.mu.Lock()
		defer s.mu.Unlock()
		more := ""
		if s.changed {
			more = `,{"name":"new"}`
		}
		return `"result":{"resultType":"complete","tools":[` + modernTool + `,{"name":"wrong","inputSchema":{"properties":{"a":{"type":"number","x-mcp-header":"A"}}}}` + more + `]}`
	case "resources/list":
		return `"result":{"resultType":"complete","resources":[{"uri":"doc://a"}]}`
	case "resources/read":
		return `"result":{"resultType":"complete","contents":[{"uri":"doc://a","text":"alpha"}]}`
	case "prompts/list":
		return `"result":{"resultType":"complete","prompts":[{"name":"review"}]}`
	case "prompts/get":
		if a := req.Params.InputResponses["q"]; a == nil {
			return `"result":{"resultType":"input_required","inputRequests":{"q":{"method":"elicitation/create","params":{"message":"Which?","requestedSchema":{"properties":{"n":{"type":"string"}}}}}}}`
		} else {
			return `"result":{"resultType":"complete","messages":[{"role":"user","content":{"type":"text","text":` + quoted(string(a)) + `}}]}`
		}
	case "tools/call":
		switch state := string(req.Params.RequestState); {
		case req.Params.Name == "new":
			return `"result":{"resultType":"input_required","inputRequests":{"s":{"method":"sampling/createMessage","params":{}}}}`
		case req.Params.Arguments["region"] == "change":
			s.mu.Lock()
			s.changed = true
			say := s.announce
			s.mu.Unlock()
			say(`"method":"notifications/tools/list_changed","params":{}`)
			return `"result":{"resultType":"complete","content":[]}`
		case req.Params.Arguments["region"] == "forever":
			return `"result":{"resultType":"input_required","inputRequests":{"r":{"method":"roots/list"}}}`
		case state == "":
			return `"result":{"resultType":"input_required","requestState":"not ready <&"}`
		case state == `"not ready <&"` || state == `"not ready \u003c\u0026"`:
			return `"result":{"resultType":"input_required","requestState":"asked","inputRequests":{
				"branch":{"method":"elicitation/create","params":{"mode":"form","message":"Which branch?","requestedSchema":{"type":"object","properties":{"b":{"type":"string"}}}}},
				"folders":{"method":"roots/list"}}}`
		}
		text := string(req.Params.InputResponses["branch"]) + string(req.Params.InputResponses["folders"]) + string(req.Params.RequestState)
		return `"result":{"resultType":"complete","content":[{"type":"text","text":` + quoted(text) + `}]}`
	}
	return `"error":{"code":-32601,"message":"no such method"}`
}

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

// line is a message for the subscription or an answer.
func rpcLine(id json.RawMessage, rest string) string {
	if id != nil {
		rest = `"id":` + string(id) + `,` + rest
	}
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(`{"jsonrpc":"2.0",` + rest + `}`)
}

func (s *modernServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req modernRequest
	if r.Method != http.MethodPost || json.Unmarshal(body, &req) != nil || req.Method == "" || len(req.ID) == 0 {
		s.fault("%s %s", r.Method, body)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	want := map[string]string{"Mcp-Method": req.Method, "MCP-Protocol-Version": modernVersion, "Mcp-Session-Id": "", "Last-Event-ID": ""}
	if want["Mcp-Name"] = req.Params.Name; req.Method == "resources/read" {
		want["Mcp-Name"] = req.Params.URI
	}
	if req.Method == "tools/call" && req.Params.Name == "où" {
		want["Mcp-Param-Region"], _ = req.Params.Arguments["region"].(string)
		want["Mcp-Param-Left"] = ""
		if in, _ := req.Params.Arguments["in"].(map[string]any); in != nil {
			want["Mcp-Param-N"] = fmt.Sprint(in["n"])
		}
	}
	w.Header().Set("Mcp-Session-Id", "ignore-me")
	for name, v := range want {
		got := r.Header.Get(name)
		if b64, ok := strings.CutPrefix(got, "=?base64?"); ok {
			b, _ := base64.StdEncoding.DecodeString(strings.TrimSuffix(b64, "?="))
			got = string(b)
		}
		if got != v && req.Method != "initialize" {
			s.fault("%s: %s is %q, not %q", req.Method, name, got, v)
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, rpcLine(req.ID, `"error":{"code":-32020,"message":"Header mismatch"}`))
			return
		}
	}
	if req.Method == "subscriptions/listen" {
		w.Header().Set("Content-Type", "text/event-stream")
		out := make(chan string, 4)
		s.subscribe(&req, func(line string) { out <- line })
		for {
			select {
			case line := <-out:
				if line == "" {
					return
				}
				fmt.Fprintf(w, ": alive\n\ndata: %s\n\n", line)
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	}
	answer := s.answer(&req)
	w.Header().Set("Content-Type", "application/json")
	if strings.HasPrefix(answer, `"error"`) {
		w.WriteHeader(http.StatusBadRequest)
	}
	fmt.Fprint(w, rpcLine(req.ID, answer))
}

// subscribe opens the subscription req, on which say sends lines; "" ends it.
func (s *modernServer) subscribe(req *modernRequest, say func(string)) {
	if n := req.Params.Notifications; len(n) != 1 || !n["toolsListChanged"] {
		s.fault("subscribed to %v", n)
	}
	s.mu.Lock()
	s.listens++
	s.announce = func(rest string) {
		if rest != "" {
			rest = rpcLine(nil, rest)
		}
		say(rest)
	}
	s.mu.Unlock()
	say(rpcLine(nil, `"method":"notifications/subscriptions/acknowledged","params":{}`))
}

// serveStdio is the server as a program. how: "modern", "silent" (an older one
// that says nothing when it is asked), "ends" (an older one that ends then),
// "slow" (modern, but its first answer is late).
func serveStdio(how string, in io.Reader, out io.Writer) {
	s := &modernServer{}
	write := func(line string) {
		s.writing.Lock()
		defer s.writing.Unlock()
		fmt.Fprintln(out, line)
	}
	if file := os.Getenv("ONLYBASH_FAKE_MCP_STARTS"); file != "" {
		if f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprint(f, "x")
			_ = f.Close()
		}
	}
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		var req modernRequest
		if json.Unmarshal(sc.Bytes(), &req) != nil || len(req.ID) == 0 {
			continue
		}
		var params struct{ Params json.RawMessage }
		_ = json.Unmarshal(sc.Bytes(), &params)
		switch {
		case how == "silent" || how == "ends":
			if req.Method == "server/discover" {
				if how == "ends" {
					return
				}
				continue
			}
			res, refusal := handle(req.Method, params.Params)
			b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
			if refusal != nil {
				b, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": refusal})
			}
			write(string(b))
		case req.Method == "subscriptions/listen":
			s.subscribe(&req, write)
		default:
			if how == "slow" {
				how = "modern"
				time.Sleep(400 * time.Millisecond)
			}
			write(rpcLine(req.ID, s.answer(&req)))
		}
	}
}

func TestModernServer(t *testing.T) {
	quickWaits(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	remote := &modernServer{}
	ts := httptest.NewServer(remote)
	defer ts.Close()
	defer ts.CloseClientConnections()
	for name, cfg := range map[string]ServerConfig{
		"http":  {URL: ts.URL},
		"stdio": {Command: exe, Env: map[string]string{"ONLYBASH_FAKE_MCP": "modern"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := &Manager{Timeout: 20 * time.Second}
			defer m.Close()
			entries := []Entry{{Name: "s", Config: cfg}}
			ctx := WithRoots(t.Context(), []string{"/work"})
			tools, st := m.Tools(ctx, entries, "")
			if st[0].State != StateConnected || st[0].Server != "modern 7" || st[0].Protocol != modernVersion {
				t.Fatalf("%+v", st[0])
			}
			names := func() (out []string) {
				for _, tool := range tools {
					out = append(out, tool.Tool.Name)
				}
				return out
			}
			// A tool whose header is wrong cannot be used over HTTP.
			if want := map[string]string{"http": "où", "stdio": "où wrong"}[name]; strings.Join(names(), " ") != want {
				t.Errorf("tools %q", names())
			}

			asked := 0
			res, err := tools[0].Call(WithAsker(ctx, func(_ context.Context, f *Form) (map[string]any, bool) {
				asked++
				return map[string]any{"b": f.Message}, true
			}), json.RawMessage(`{"region":" süd\n","in":{"n":42.0},"left":null}`))
			want := `{"action":"accept","content":{"b":"Which branch?"}}{"roots":[{"name":"work","uri":"file:///work"}]}"asked"`
			if err != nil || res.Text() != want || asked != 1 {
				t.Errorf("asked %d times: %+v %v", asked, res, err)
			}
			if _, err = tools[0].Call(ctx, json.RawMessage(`{"region":"forever"}`)); err == nil || !strings.Contains(err.Error(), "goes on asking") {
				t.Error("asked for ever:", err)
			}

			live := st[0].Live
			if text, err := live.Read(ctx, "doc://a"); err != nil || text != "alpha" {
				t.Error("resource:", text, err)
			}
			if text, err := live.Prompt(ctx, &live.Prompts[0], ""); err != nil || text != `{"action":"decline"}` {
				t.Error("prompt:", text, err)
			}

			if name == "http" {
				eventually(t, "a subscription", func() bool { remote.mu.Lock(); defer remote.mu.Unlock(); return remote.listens == 1 })
				remote.announce("") // it ends, and is opened again
				eventually(t, "what was missed is read again", live.Changed)
				tools, _ = m.Tools(ctx, entries, "")
			}
			if _, err := tools[0].Call(ctx, json.RawMessage(`{"region":"change"}`)); err != nil {
				t.Error(err)
			}
			eventually(t, "the change is seen", live.Changed)
			tools, _ = m.Tools(ctx, entries, "")
			if !slices.Contains(names(), "new") {
				t.Fatalf("after the change: %q", names())
			}
			if _, err = tools[0].Call(ctx, nil); err == nil || !strings.Contains(err.Error(), `"sampling/createMessage"`) {
				t.Error("something we do not have:", err)
			}
		})
	}
	if len(remote.wrong) > 0 {
		t.Errorf("the server refused:\n%s", strings.Join(remote.wrong, "\n"))
	}
}

// The servers of before get the handshake, whatever they do when asked.
func TestOlderServers(t *testing.T) {
	was := askLimit
	askLimit = 150 * time.Millisecond
	defer func() { askLimit = was }()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		how, protocol string
		starts, again int // of the program, for the first connection and with the second
	}{{"1", ProtocolVersion, 1, 2}, {"silent", ProtocolVersion, 1, 2}, {"ends", ProtocolVersion, 2, 3}, {"slow", modernVersion, 1, 2}} {
		file := t.TempDir() + "/starts"
		cfg := ServerConfig{Command: exe, Env: map[string]string{"ONLYBASH_FAKE_MCP": c.how, "ONLYBASH_FAKE_MCP_STARTS": file}}
		for i, starts := range []int{c.starts, c.again} {
			began := time.Now()
			client, err := Connect(t.Context(), cfg, "", "")
			if err != nil {
				t.Errorf("%s: %v", c.how, err)
				continue
			}
			if tools, err := client.ListTools(t.Context()); err != nil || len(tools) != 2 || client.Protocol != c.protocol {
				t.Errorf("%s: %d tools, %s, %v", c.how, len(tools), client.Protocol, err)
			}
			_ = client.Close()
			if n, _ := os.ReadFile(file); c.how != "1" && len(n) != starts {
				t.Errorf("%s: started %d times", c.how, len(n))
			}
			if _, known := silent.Load(cfg.Hash()); known != (c.how == "silent" || c.how == "ends") {
				t.Errorf("%s: kept in mind %t (%d, %s)", c.how, known, i, time.Since(began))
			}
		}
	}
	// A server that knows only the new revision, when that is turned off.
	t.Setenv("MCP_PROTOCOL_NEGOTIATION", "legacy")
	_, err = Connect(t.Context(), ServerConfig{Command: exe, Env: map[string]string{"ONLYBASH_FAKE_MCP": "modern"}}, "", "")
	if err == nil || !strings.Contains(err.Error(), "speaks only MCP 2026-07-28") || !strings.Contains(err.Error(), "MCP_PROTOCOL_NEGOTIATION") {
		t.Error(err)
	}
}

func TestVerdict(t *testing.T) {
	for in, want := range map[string]string{
		`{"supportedVersions":["2025-11-25","2026-07-28"]}`: "modern",
		`{"supportedVersions":["2025-11-25"]}`:              "older",
		`{"supportedVersions":["2030-01-01"]}`:              "none",
		`{}`:                                                "older", `null`: "older", `[1]`: "older",
		`-32601`: "older", `-32000`: "older", `-32020`: "modern", `-32021`: "modern", `-32022`: "older",
		`-32022 {"supported":["2026-07-28"]}`: "modern", `-32022 {"supported":["2030-01-01"]}`: "none",
	} {
		r := reply{raw: json.RawMessage(in)}
		if code, data, _ := strings.Cut(in, " "); strings.HasPrefix(in, "-") {
			refusal := &rpcError{Data: json.RawMessage(data)}
			_, _ = fmt.Sscan(code, &refusal.Code)
			r = reply{err: refusal}
		}
		d, err := r.verdict()
		got := "older"
		if err != nil {
			got = "none"
		} else if d != nil {
			got = "modern"
		}
		if got != want {
			t.Errorf("%s: %s, not %s", in, got, want)
		}
	}
}

func TestMirrors(t *testing.T) {
	for in, want := range map[string]string{
		`{"properties":{"a":{"type":"string","x-mcp-header":"A"},"o":{"properties":{"b":{"type":"integer","x-mcp-header":"B"}}}}}`: "Mcp-Param-A[a] Mcp-Param-B[o b]",
		`{"properties":{"x-mcp-header":{"type":"string"}},"$defs":{"x-mcp-header":{}},"default":{"x-mcp-header":1}}`:               "",
		`{"x-mcp-header":"A","type":"string"}`:                                                               "error",
		`{"properties":{"a":{"type":"number","x-mcp-header":"A"}}}`:                                          "error",
		`{"properties":{"a":{"type":"string","x-mcp-header":"A\r\nB"}}}`:                                     "error",
		`{"properties":{"a":{"type":"string","x-mcp-header":""}}}`:                                           "error",
		`{"properties":{"a":{"type":"string","x-mcp-header":"A"},"b":{"type":"string","x-mcp-header":"a"}}}`: "error",
		`{"properties":{"a":{"items":{"type":"string","x-mcp-header":"A"}}}}`:                                "error",
		`{"oneOf":[{"properties":{"a":{"type":"string","x-mcp-header":"A"}}}]}`:                              "error",
		`{"$defs":{"d":{"type":"string","x-mcp-header":"A"}}}`:                                               "error",
	} {
		var schema map[string]any
		if err := json.Unmarshal([]byte(in), &schema); err != nil {
			t.Fatal(err)
		}
		list, err := mirrors(schema)
		var got []string
		for _, m := range list {
			got = append(got, m.header+fmt.Sprint(m.path))
		}
		if s := strings.Join(got, " "); err != nil && want != "error" || err == nil && s != want {
			t.Errorf("%s: %q %v", in, s, err)
		}
	}
	for in, want := range map[string]string{
		"us-west1": "us-west1", "Hello, 世界": "=?base64?SGVsbG8sIOS4lueVjA==?=", " padded ": "=?base64?IHBhZGRlZCA=?=",
		"line1\nline2": "=?base64?bGluZTEKbGluZTI=?=", "=?base64?literal?=": "=?base64?PT9iYXNlNjQ/bGl0ZXJhbD89?=", "": "",
	} {
		if got := headerValue(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	at := mirror{path: []string{"a"}}
	for in, want := range map[string]string{`{"a":-7}`: "-7", `{"a":4.0e1}`: "40", `{"a":1.5}`: "none", `{"a":9007199254740993}`: "none", `{"a":null}`: "none", `{}`: "none", `{"a":true}`: "true", `{"a":{}}`: "none"} {
		got, ok := at.text(json.RawMessage(in))
		if !ok {
			got = "none"
		}
		if got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}
