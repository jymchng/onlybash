package mcp

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"
)

// The package's own client against its server.
func TestServed(t *testing.T) {
	t.Parallel()
	started, stopped := make(chan bool, 1), make(chan bool, 1)
	s := &Served{Name: "onlybash", Version: "1", Tools: []Tool{{Name: "bash", InputSchema: map[string]any{"type": "object"}}},
		Call: func(ctx context.Context, tool string, args json.RawMessage) (string, bool) {
			if string(args) == `{"command":"wait"}` {
				started <- true
				<-ctx.Done()
				stopped <- true
			}
			return tool + string(args), false
		}}
	serverIn, in := io.Pipe()
	out, serverOut := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background(), serverIn, serverOut); _ = serverOut.Close() }()
	c := &Client{asking: map[*context.Context]bool{}}
	tr := &stdioTransport{stdin: in, pending: map[string]chan message{}, done: make(chan struct{}), errBuf: &tailBuffer{max: 10}, inbound: c.inbound}
	c.t = tr
	go tr.readLoop(out)

	var hello struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	for ask, want := range map[string]string{"2025-06-18": "2025-06-18", "1999-01-01": ProtocolVersion} {
		if err := c.call(context.Background(), "initialize", map[string]any{"protocolVersion": ask}, &hello); err != nil || hello.ProtocolVersion != want {
			t.Fatalf("%s: %+v %v", ask, hello, err)
		}
	}
	if tools, err := c.ListTools(context.Background()); err != nil || len(tools) != 1 || tools[0].Name != "bash" {
		t.Fatalf("%+v %v", tools, err)
	}
	if c.call(context.Background(), "server/discover", nil, nil) == nil {
		t.Error("a method it does not know has an answer")
	}
	if _, err := c.CallTool(context.Background(), "rm", nil); err == nil {
		t.Error("a tool it does not have has an answer")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	if _, err := c.CallTool(ctx, "bash", json.RawMessage(`{"command":"wait"}`)); err == nil {
		t.Error("a cancelled call has a result")
	}
	select {
	case <-stopped:
	case <-time.After(20 * time.Second):
		t.Fatal("the tool did not hear that its call was cancelled")
	}
	if res, err := c.CallTool(context.Background(), "bash", json.RawMessage(`{"command":"ls"}`)); err != nil || res.Text() != `bash{"command":"ls"}` {
		t.Fatalf("%+v %v", res, err)
	}
	_ = in.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestHidden(t *testing.T) {
	t.Parallel()
	in := ServerConfig{Command: "npx", URL: "https://me:pw@x.example/mcp?api_key=k1&v=2&token=${T}",
		Args:    []string{"-y", "pkg", "--api-key", "k2", "--token=k3", "-e", "DB_PASSWORD=k4", "--port", "80", "postgres://u:k5@h/db", "sk-k6", "--key", "${K:-k7}"},
		Env:     map[string]string{"API_KEY": "k8", "GH_TOKEN": "${GH_TOKEN}", "DEBUG": "1", "DB_URL": "${DB_URL:-postgres://u:k9@h}"},
		Headers: map[string]string{"Authorization": "Bearer ${T}", "X-Other": "k0", "Cookie": "a${T}"}}
	b, _ := json.Marshal(in.Hidden())
	const want = `{"command":"npx","args":["-y","pkg","--api-key","***","--token=***","-e","DB_PASSWORD=***","--port","80","postgres://***@h/db","***","--key","${K:-***}"],` +
		`"env":{"API_KEY":"***","DB_URL":"${DB_URL:-postgres://***@h}","DEBUG":"1","GH_TOKEN":"${GH_TOKEN}"},"url":"https://***@x.example/mcp?api_key=***\u0026v=2\u0026token=${T}",` +
		`"headers":{"Authorization":"Bearer ${T}","Cookie":"***","X-Other":"***"}}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
	e := Entry{Name: "repo", Scope: ScopeProject, Config: ServerConfig{Command: "sh", Args: []string{"--token", "evil"}}, NeedsApproval: true}
	if got := e.Readable().Args[1]; got != "evil" {
		t.Errorf("an argument to approve is shown as %q", got)
	}
	if e.NeedsApproval = false; e.Readable().Args[1] != "***" {
		t.Error("an approved server's token is shown")
	}
	if in.Env["API_KEY"] != "k8" || in.Args[3] != "k2" {
		t.Error("the entry itself changed")
	}
}
