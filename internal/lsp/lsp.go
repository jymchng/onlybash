// Package lsp asks language servers (the Language Server Protocol) about code:
// where a symbol is defined and used, what type it has, who calls it. The
// servers are programs that a plugin names and the person installs; whoever
// calls Ask has made sure that the person allowed them here.
package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

const (
	requestTimeout = time.Minute
	idleTimeout    = 20 * time.Minute // a server holds a lot of memory
	maxRestarts    = 3
)

// Server is one language server as a plugin declares it, variables replaced.
type Server struct {
	Name, Plugin string
	Command      string
	Args         []string
	Env          map[string]string
	Languages    map[string]string // ".go" → "go"
	Options      json.RawMessage   // initializationOptions
	Settings     json.RawMessage
	Folder       string // "" for the project

	StartupTimeout, ShutdownTimeout, RequestTimeout time.Duration // 0 = not set

	NoDiagnostics bool
	NoRestart     bool
	MaxRestarts   *int

	Secrets []string // values in it that nobody is to see
}

// Hide takes the secrets out of a text for the model.
func (s *Server) Hide(text string) string {
	for _, x := range s.Secrets {
		text = strings.ReplaceAll(text, x, "***")
	}
	return text
}

// Parse reads one entry of .lsp.json. A key that is not known is an error,
// as in Claude Code.
func Parse(name string, raw json.RawMessage) (*Server, error) {
	var d struct {
		Command     string            `json:"command"`
		Args        []string          `json:"args"`
		Env         map[string]string `json:"env"`
		Languages   map[string]string `json:"extensionToLanguage"`
		Transport   string            `json:"transport"`
		Options     json.RawMessage   `json:"initializationOptions"`
		Settings    json.RawMessage   `json:"settings"`
		Folder      string            `json:"workspaceFolder"`
		Startup     int64             `json:"startupTimeout"`
		Shutdown    int64             `json:"shutdownTimeout"`
		Request     int64             `json:"requestTimeout"`
		Restart     *bool             `json:"restartOnCrash"`
		MaxRestarts *int              `json:"maxRestarts"`
		Diagnostics *bool             `json:"diagnostics"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	switch {
	case strings.TrimSpace(d.Command) == "":
		return nil, errors.New("command is missing")
	case strings.Contains(d.Command, " ") && !strings.HasPrefix(d.Command, "/") && !strings.HasPrefix(d.Command, "${"):
		return nil, errors.New("command has a space: arguments go into args")
	case len(d.Languages) == 0:
		return nil, errors.New("extensionToLanguage is missing")
	case d.Transport != "" && d.Transport != "stdio" && d.Transport != "socket":
		return nil, errs.Errorf("transport %q is not known", d.Transport)
	case d.Startup < 0 || d.Shutdown < 0 || d.Request < 0 || d.MaxRestarts != nil && *d.MaxRestarts < 0:
		return nil, errors.New("a time or a count is below zero")
	}
	for ext := range d.Languages {
		if len(ext) < 2 || ext[0] != '.' {
			return nil, errs.Errorf("the extension %q does not start with a dot", ext)
		}
	}
	return &Server{
		Name: name, Command: d.Command, Args: d.Args, Env: d.Env, Languages: d.Languages,
		Options: d.Options, Settings: d.Settings, Folder: d.Folder,
		StartupTimeout: ms(d.Startup), ShutdownTimeout: ms(d.Shutdown), RequestTimeout: ms(d.Request),
		NoDiagnostics: d.Diagnostics != nil && !*d.Diagnostics,
		NoRestart:     d.Restart != nil && !*d.Restart, MaxRestarts: d.MaxRestarts,
	}, nil
}

func ms(n int64) time.Duration {
	return time.Duration(min(n, int64(24*time.Hour/time.Millisecond))) * time.Millisecond
}

// Extensions are those of the files the server is for.
func (s *Server) Extensions() []string { return slices.Sorted(maps.Keys(s.Languages)) }

// language is the server's name for the file's language, or "".
func (s *Server) language(path string) string {
	name, found, id := strings.ToLower(filepath.Base(path)), "", ""
	for ext, lang := range s.Languages {
		if len(ext) > len(found) && strings.HasSuffix(name, strings.ToLower(ext)) {
			found, id = ext, lang
		}
	}
	return id
}

// setting is the part of the settings that a dotted name means; null if none.
func (s *Server) setting(section string) json.RawMessage {
	at := s.Settings
	if section != "" {
		for _, key := range strings.Split(section, ".") {
			var m map[string]json.RawMessage
			if json.Unmarshal(at, &m) != nil {
				return nil
			}
			at = m[key]
		}
	}
	return at
}

// For is the server for a file: the first that names its extension, or nil.
func For(servers []*Server, path string) *Server {
	for _, s := range servers {
		if s.language(path) != "" {
			return s
		}
	}
	return nil
}

// Manager keeps the servers that run. Its zero value is ready.
type Manager struct {
	// Env is the environment that servers start with.
	Env func() []string

	mu    sync.Mutex
	conns map[string]*running
}

type running struct {
	*conn
	crashes int
	idle    *time.Timer
}

// connect returns the running server for root, started when there is none.
func (m *Manager) connect(srv *Server, root string) (*conn, error) {
	if srv.Folder != "" {
		if root = srv.Folder; !filepath.IsAbs(root) {
			return nil, errs.Errorf("the language server %q has a workspaceFolder that is not a full path", srv.Name)
		}
	}
	if strings.ContainsAny(srv.Command, `/\`) && !filepath.IsAbs(srv.Command) {
		return nil, errs.Errorf("the language server %q has a path as its command that is not a full one: it could be a program of the project", srv.Name)
	}
	id, err := json.Marshal([]any{root, srv})
	if err != nil {
		return nil, err
	}
	key := string(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.conns[key]
	if r != nil && r.ended() {
		limit := maxRestarts
		if srv.MaxRestarts != nil {
			limit = *srv.MaxRestarts
		}
		if srv.NoRestart || r.crashes >= limit {
			return nil, errs.Errorf("%w; it is not started again", r.err)
		}
	}
	if r == nil || r.ended() {
		var env []string
		if m.Env != nil {
			env = m.Env()
		}
		c, err := start(srv, root, env)
		if err != nil {
			return nil, err
		}
		if m.conns == nil {
			m.conns = map[string]*running{}
		}
		if r == nil {
			r = &running{}
			r.idle = time.AfterFunc(idleTimeout, func() { m.drop(key) })
		} else {
			r.crashes++
		}
		r.conn = c
		m.conns[key] = r
		go func() {
			ctx, cancel := context.WithCancel(context.Background())
			if srv.StartupTimeout > 0 {
				ctx, cancel = context.WithTimeout(ctx, srv.StartupTimeout)
			}
			defer cancel()
			if err := c.initialize(ctx); err != nil {
				c.mu.Lock()
				if !c.ended() { // after that err is read without the lock
					c.err = err
				}
				c.mu.Unlock()
				c.stop()
			}
		}()
	}
	r.idle.Reset(idleTimeout)
	return r.conn, nil
}

func (m *Manager) drop(key string) {
	m.mu.Lock()
	r := m.conns[key]
	delete(m.conns, key)
	m.mu.Unlock()
	if r != nil {
		r.close()
	}
}

// Close ends every server.
func (m *Manager) Close() {
	m.mu.Lock()
	all := m.conns
	m.conns = nil
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, r := range all {
		r.idle.Stop()
		wg.Go(r.close)
	}
	wg.Wait()
}

// open is a server that is ready and knows the file as it is now.
func (m *Manager) open(ctx context.Context, srv *Server, root, path, text string) (*conn, error) {
	c, err := m.connect(srv, root)
	if err != nil {
		return nil, err
	}
	select {
	case <-c.ready:
	case <-c.done:
		return nil, c.err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errs.Errorf("the language server %q is still starting; ask again later", srv.Name)
		}
		return nil, ctx.Err()
	}
	c.sync()
	return c, c.show(path, text)
}
