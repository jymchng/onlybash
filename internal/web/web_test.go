package web

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
)

const controlKey = "control-key-that-no-browser-may-see"

// script is the model: what it answers to the last message.
type script func(ctx context.Context, req model.Request) model.Message

func (script) Name() string { return "fake" }

func (f script) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	m := f(ctx, req)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.Role = model.RoleAssistant
	return &model.Response{Message: m}, nil
}

func say(text string) model.Message { return model.Message{Content: text} }

func bash(command string) model.Message {
	args, _ := json.Marshal(map[string]string{"command": command})
	return model.Message{ToolCalls: []model.ToolCall{{ID: "call_1", Name: "bash", Arguments: string(args)}}}
}

// lab is a daemon with the browser UI in front of it.
type lab struct {
	t       *testing.T
	daemon  *server.Server
	api     *client.Client // a terminal's
	web     *Server
	devices *Devices
	url     string
	dir     string // the project

	mu   sync.Mutex
	seen []string // the requests that reached the daemon
}

func newLab(t *testing.T, fn script) *lab {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir, cfg.APIToken = "fake", "fake-1", "local", t.TempDir(), controlKey
	cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "m1", "memory", 30*time.Second
	if fn == nil {
		fn = func(context.Context, model.Request) model.Message { return say("fine") }
	}
	d, err := server.New(context.Background(), cfg, server.Options{Version: "test", Provider: fn, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	l := &lab{t: t, daemon: d, dir: t.TempDir()}
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		l.seen = append(l.seen, r.Method+" "+r.URL.Path)
		l.mu.Unlock()
		d.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(hs.Close)
	now := core.Now()
	if err := d.Store.CreateAgent(context.Background(), &core.Agent{ID: "agt_w", Name: "main", Labels: map[string]string{"auto": "true", "auto_kind": "cli"}, Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	l.api = client.New(hs.URL, client.WithToken(controlKey))
	l.devices = OpenDevices(home)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.web = New(Options{Reach: Reach{Addr: ln.Addr().String()}, API: client.New(hs.URL, client.WithToken(controlKey)), Devices: l.devices, Version: "test",
		Page: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the page") })})
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- l.web.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	l.url = "http://" + ln.Addr().String()
	return l
}

// turn starts a conversation as a terminal does.
func (l *lab) turn(text string, mode core.PermissionMode, extra map[string]string) *core.Task {
	l.t.Helper()
	meta := map[string]string{"project_dir": l.dir, "interactive": "true", "no_approval_queue": "true"}
	for k, v := range extra {
		meta[k] = v
	}
	exec := core.DefaultExecutionConfig()
	exec.PermissionMode = mode
	ref, err := l.api.SubmitTask(context.Background(), "agt_w", client.TaskSubmit{Input: text, Execution: &exec, Metadata: meta}, "")
	if err != nil {
		l.t.Fatal(err)
	}
	var out *core.Task
	l.until("the conversation", func() bool {
		out, err = l.api.GetTask(context.Background(), ref.TaskID)
		return err == nil && out.SessionID != ""
	})
	return out
}

func (l *lab) over(id string) *core.Task {
	l.t.Helper()
	var out *core.Task
	l.until("the end of "+id, func() bool {
		t, err := l.api.GetTask(context.Background(), id)
		out = t
		return err == nil && t.State.Terminal()
	})
	return out
}

func (l *lab) until(what string, ok func() bool) {
	l.t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			l.t.Fatal("never came: " + what)
		}
	}
}

// browser is one that is signed in, or not yet.
type browser struct {
	l   *lab
	hc  *http.Client
	key string
}

func (l *lab) stranger() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{l: l, hc: &http.Client{Jar: jar, Transport: &http.Transport{}}, key: "1"}
}

func (l *lab) browser() *browser {
	l.t.Helper()
	b := l.stranger()
	code, err := l.devices.NewCode()
	if err != nil {
		l.t.Fatal(err)
	}
	var in struct{ Key string }
	if st, body := b.do("POST", "/web/sign-in", map[string]string{"code": code}, nil); st != 200 || json.Unmarshal([]byte(body), &in) != nil || in.Key == "" {
		l.t.Fatalf("sign in: %d %s", st, body)
	}
	b.key = in.Key
	return b
}

// do sends what the page would, with headers changed by edit.
func (b *browser) do(method, path string, body any, edit func(*http.Request)) (int, string) {
	b.l.t.Helper()
	resp := b.open(method, path, body, edit)
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func (b *browser) open(method, path string, body any, edit func(*http.Request)) *http.Response {
	b.l.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = strings.NewReader(string(raw))
	}
	req, _ := http.NewRequest(method, b.l.url+path, rd)
	h := req.Header
	h.Set("Sec-Fetch-Site", "same-origin")
	h.Set(KeyHeader, b.key)
	if method != "GET" {
		h.Set("Content-Type", "application/json")
		h.Set("Origin", b.l.url)
	}
	if edit != nil {
		edit(req)
	}
	resp, err := b.hc.Do(req)
	if err != nil {
		b.l.t.Fatal(err)
	}
	return resp
}

func (b *browser) get(path string, out any) {
	b.l.t.Helper()
	st, body := b.do("GET", path, nil, nil)
	if st != 200 {
		b.l.t.Fatalf("GET %s: %d %s", path, st, body)
	}
	if err := json.Unmarshal([]byte(body), out); err != nil {
		b.l.t.Fatal(err)
	}
}

// question waits for the one that is pending.
func (b *browser) question() approval {
	b.l.t.Helper()
	var in struct{ Approvals []approval }
	b.l.until("a question", func() bool {
		b.get("/v1/approvals?state=pending", &in)
		return len(in.Approvals) > 0
	})
	return in.Approvals[0]
}

// frame is one event of a stream.
type frame struct {
	id   string
	data string
}

// read sends the frames of a stream until it ends.
func read(r io.Reader) <-chan frame {
	ch := make(chan frame, 1000)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(r)
		sc.Buffer(nil, 1<<20)
		var f frame
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "id: "); ok {
				f.id = v
			}
			if v, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				f.data = v
				ch <- f
				f = frame{}
			}
		}
	}()
	return ch
}

func errCode(body string) string {
	var in struct{ Error struct{ Code string } }
	_ = json.Unmarshal([]byte(body), &in)
	return in.Error.Code
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
