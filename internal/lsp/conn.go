package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
)

const maxMessage = 64 << 20

// message is a request, a notification or an answer of JSON-RPC 2.0.
type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// conn is one running language server.
type conn struct {
	srv   *Server
	root  string
	stop  context.CancelFunc
	stdin io.WriteCloser
	began time.Time

	write sync.Mutex // one message at a time

	mu      sync.Mutex
	next    int
	waiting map[string]chan message
	err     error         // why it ended
	done    chan struct{} // closed when it ended
	stderr  []byte        // the end of it

	busy map[string]bool // what the server said it is at, under mu

	ready chan struct{} // closed when initialize was answered
	files files
	asked atomic.Bool // it was idle once after a file was shown

	found map[string]published // what it says about files, under mu
}

// start runs the server's program in root. ready is closed when it can answer.
func start(srv *Server, root string, env []string) (*conn, error) {
	path, err := exec.LookPath(srv.Command)
	if err != nil {
		if errors.Is(err, exec.ErrDot) {
			return nil, errs.Errorf("%q was found only in the current folder, and is not started from there", srv.Command)
		}
		return nil, errs.Errorf("Executable not found in $PATH: %q. The person installs the language server; use bash meanwhile", srv.Command)
	}
	ctx, stop := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, path, srv.Args...)
	cmd.Dir, cmd.Env = root, env
	for k, v := range srv.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	sandbox.KillAll(cmd)
	c := &conn{srv: srv, root: root, stop: stop, began: time.Now(), waiting: map[string]chan message{}, done: make(chan struct{}), ready: make(chan struct{}), busy: map[string]bool{}, found: map[string]published{}}
	c.files.open = map[string]openFile{}
	cmd.Stderr = (*tail)(c)
	stdin, err := cmd.StdinPipe()
	if err == nil {
		c.stdin = stdin
		var stdout io.ReadCloser
		if stdout, err = cmd.StdoutPipe(); err == nil {
			var over func()
			if over, err = sandbox.Start(cmd); err == nil {
				go func() {
					err := c.read(bufio.NewReader(stdout))
					stop()
					_ = cmd.Wait()
					over()
					c.end(err)
				}()
			}
		}
	}
	if err != nil {
		stop()
		return nil, errs.Errorf("start the language server %q: %w", srv.Name, err)
	}
	return c, nil
}

// tail keeps the end of what the server writes to stderr.
type tail conn

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stderr = append(t.stderr, p...)
	t.stderr = t.stderr[max(0, len(t.stderr)-2048):]
	return len(p), nil
}

func (c *conn) end(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.err != nil: // it was stopped, because it did not start well
		err = c.err
	case errors.Is(err, io.EOF):
		err = errors.New("it ended")
	}
	c.err = errs.Errorf("the language server %q stopped: %w", c.srv.Name, err)
	if said := strings.TrimSpace(string(c.stderr)); said != "" {
		c.err = errs.Errorf("%w: %s", c.err, said)
	}
	close(c.done)
}

func (c *conn) ended() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// read takes messages until the server ends.
func (c *conn) read(r *bufio.Reader) error {
	for {
		size := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return err
			}
			if line = strings.TrimSpace(line); line == "" {
				break
			}
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(k, "Content-Length") {
				if size, err = strconv.Atoi(strings.TrimSpace(v)); err != nil {
					return err
				}
			}
		}
		if size < 0 || size > maxMessage {
			return errs.Errorf("a message of %d bytes", size)
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		var in struct {
			message
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &in) != nil {
			continue
		}
		if in.Method != "" {
			if len(in.ID) > 0 {
				// Not here: the server may read only after we read on.
				go c.answer(in.ID, in.Method, in.Params)
			} else if in.Method == "textDocument/publishDiagnostics" {
				c.publish(in.Params)
			} else if in.Method == "$/progress" {
				c.progress(in.Params)
			}
			continue
		}
		c.mu.Lock()
		ch := c.waiting[string(in.ID)]
		delete(c.waiting, string(in.ID))
		c.mu.Unlock()
		if ch != nil {
			ch <- in.message
		}
	}
}

// progress notes what the server begins and ends, such as reading the project.
func (c *conn) progress(params json.RawMessage) {
	var p struct {
		Token json.RawMessage `json:"token"`
		Value struct {
			Kind string `json:"kind"`
		} `json:"value"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	c.mu.Lock()
	switch p.Value.Kind {
	case "begin":
		c.busy[string(p.Token)] = true
	case "end":
		delete(c.busy, string(p.Token))
	}
	c.mu.Unlock()
}

// firstWait is how long a new server has to begin its reading; tests
// shorten it.
var firstWait = 1500 * time.Millisecond

// settled waits until the server has read the project, as far as it says: an
// answer from before would leave out places without a word. false means that
// it may not have.
func (c *conn) settled(ctx context.Context) bool {
	if time.Since(c.began) > time.Minute && !c.working() {
		return true
	}
	wait := 300 * time.Millisecond // it begins, or begins the next thing
	if !c.asked.Load() {
		wait = firstWait
	}
	idle := time.Now()
	for end := idle.Add(20 * time.Second); time.Now().Before(end); {
		if c.working() {
			idle = time.Now()
		} else if time.Since(idle) >= wait {
			c.asked.Store(true)
			return true
		}
		select {
		case <-time.After(30 * time.Millisecond):
		case <-c.done:
			return false
		case <-ctx.Done():
			return false
		}
	}
	return false
}

func (c *conn) working() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.busy) > 0
}

// answer replies to what the server asks. It changes no file: an edit it
// wants to make is refused.
func (c *conn) answer(id json.RawMessage, method string, params json.RawMessage) {
	out := message{ID: id}
	var result any
	switch method {
	case "workspace/configuration":
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		_ = json.Unmarshal(params, &p)
		list := make([]any, len(p.Items))
		for i, item := range p.Items {
			list[i] = c.srv.setting(item.Section)
		}
		result = list
	case "workspace/workspaceFolders":
		result = c.folders()
	case "workspace/applyEdit":
		result = map[string]any{"applied": false}
	case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create", "window/showMessageRequest":
	default:
		out.Error = &rpcError{-32601, "not supported"}
	}
	if out.Error == nil {
		out.Result, _ = json.Marshal(result)
	}
	_ = c.send(out)
}

func (c *conn) send(m message) error {
	m.Version = "2.0"
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.write.Lock()
	defer c.write.Unlock()
	_, err = fmt.Fprintf(c.stdin, "Content-Length: %d\r\n\r\n%s", len(data), data)
	return err
}

func (c *conn) notify(method string, params any) error {
	return c.send(message{Method: method, Params: params})
}

// call sends a request and reads its answer into result.
func (c *conn) call(ctx context.Context, method string, params, result any) error {
	c.mu.Lock()
	c.next++
	id := strconv.Itoa(c.next)
	ch := make(chan message, 1)
	c.waiting[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}()
	if err := c.send(message{ID: json.RawMessage(id), Method: method, Params: params}); err != nil && !c.ended() {
		return err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return m.Error
		}
		if len(m.Result) == 0 || result == nil {
			return nil
		}
		return json.Unmarshal(m.Result, result)
	case <-c.done:
		return c.err
	case <-ctx.Done():
		_ = c.notify("$/cancelRequest", map[string]any{"id": json.RawMessage(id)})
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errs.Errorf("the language server %q did not answer in time", c.srv.Name)
		}
		return ctx.Err()
	}
}

func (e *rpcError) Error() string {
	return fmt.Sprintf("the language server says: %s (%d)", e.Message, e.Code)
}

func (c *conn) folders() []any {
	return []any{map[string]any{"uri": toURI(c.root), "name": filepath.Base(c.root)}}
}

// initialize opens the session, and closes ready when the server has answered.
func (c *conn) initialize(ctx context.Context) error {
	link := map[string]any{"linkSupport": true}
	err := c.call(ctx, "initialize", map[string]any{
		"processId": nil, "rootUri": toURI(c.root), "rootPath": c.root, "workspaceFolders": c.folders(),
		"clientInfo": map[string]any{"name": "onlybash"}, "initializationOptions": c.srv.Options,
		"capabilities": map[string]any{
			"window": map[string]any{"workDoneProgress": true},
			"workspace": map[string]any{"configuration": true, "workspaceFolders": true, "didChangeConfiguration": map[string]any{},
				"didChangeWatchedFiles": map[string]any{"dynamicRegistration": true}},
			"textDocument": map[string]any{
				"synchronization": map[string]any{"didSave": true}, "publishDiagnostics": map[string]any{}, "definition": link, "implementation": link, "references": map[string]any{}, "callHierarchy": map[string]any{},
				"hover":          map[string]any{"contentFormat": []string{"plaintext", "markdown"}},
				"documentSymbol": map[string]any{"hierarchicalDocumentSymbolSupport": true},
			},
		},
	}, nil)
	if err != nil {
		return err
	}
	if err := c.notify("initialized", map[string]any{}); err != nil {
		return err
	}
	if len(c.srv.Settings) > 0 {
		if err := c.notify("workspace/didChangeConfiguration", map[string]any{"settings": c.srv.Settings}); err != nil {
			return err
		}
	}
	close(c.ready)
	return nil
}

// close lets the server end by itself for a moment, and then ends it.
func (c *conn) close() {
	limit := c.srv.ShutdownTimeout
	if limit <= 0 || limit > 5*time.Second { // nobody waits a minute to leave
		limit = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	if c.call(ctx, "shutdown", nil, nil) == nil {
		_ = c.notify("exit", nil)
		select {
		case <-c.done:
		case <-ctx.Done():
		}
	}
	c.stop()
	<-c.done
}
