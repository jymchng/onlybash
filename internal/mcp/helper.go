package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/shell"
)

const (
	helperTimeout = 10 * time.Second
	maxHeaders    = 64 << 10 // bytes a headersHelper may print
)

// credentialRE is the name of an environment variable that a helper from a
// repository or a plugin does not get.
var credentialRE = lazyregexp.New(`(?i)TOKEN|SECRET|PASSW|KEY|AUTH|CREDENTIAL|^ANTHROPIC_CUSTOM_HEADERS$`)

// refusedError is a 401 or 403 of the server.
type refusedError struct{ error }

func (e refusedError) Unwrap() error { return e.error }

func refused(status int, err error) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return refusedError{err}
	}
	return err
}

// workdir is where a stdio server starts.
func (e *Entry) workdir(dir string) string {
	if e.Config.Cwd == "" {
		return dir
	}
	if e.Root != "" {
		dir = e.Root
	}
	if filepath.IsAbs(e.Config.Cwd) {
		return e.Config.Cwd
	}
	return filepath.Join(dir, e.Config.Cwd)
}

// withHelper returns cfg, already expanded, with the headers its headersHelper
// prints. One that prints an Authorization header takes the place of OAuth.
func (e *Entry) withHelper(ctx context.Context, cfg ServerConfig, dir, home string) (ServerConfig, error) {
	if cfg.HeadersHelper == "" || cfg.Transport() == TypeStdio {
		return cfg, nil
	}
	ctx, cancel := context.WithTimeout(ctx, helperTimeout)
	defer cancel()
	cmd := shell.Command(ctx, shell.Path(), cfg.HeadersHelper)
	cmd.Dir = dir
	env, url := os.Environ(), cfg.URL
	switch e.Scope {
	case ScopeProject, ScopePlugin:
		env, url = withoutCredentials(env, url)
	case ScopeUser:
		cmd.Dir = home
	}
	env = append(env, "CLAUDE_CODE_MCP_SERVER_NAME="+e.Name, "CLAUDE_CODE_MCP_SERVER_URL="+url)
	if e.Root != "" {
		cmd.Dir = e.Root
		env = append(env, "CLAUDE_PLUGIN_ROOT="+e.Root)
	}
	cmd.Env = env
	var out, diag tailBuffer
	out.max, diag.max = maxHeaders+1, 4096
	cmd.Stdout, cmd.Stderr = &out, &diag
	setProcessGroup(cmd)
	cmd.Cancel = func() error { killProcessGroup(cmd); return nil }
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return cfg, errors.New("the headersHelper took over 10 seconds")
	}
	if err != nil {
		if s := lastLine(strings.TrimSpace(diag.String())); s != "" {
			err = errs.Errorf("%w (stderr: %s)", err, s)
		}
		return cfg, errs.Errorf("headersHelper: %w", err)
	}
	// What it printed is never shown: it holds the credential.
	var printed map[string]*string
	text := bytes.TrimSpace([]byte(out.String()))
	if len(text) > maxHeaders || json.Unmarshal(text, &printed) != nil || printed == nil {
		return cfg, errors.New("the headersHelper did not print a JSON object of strings")
	}
	headers := map[string]string{}
	for k, v := range cfg.Headers {
		headers[http.CanonicalHeaderKey(k)] = v
	}
	for k, v := range printed {
		if v == nil {
			return cfg, errors.New("the headersHelper did not print a JSON object of strings")
		}
		k = http.CanonicalHeaderKey(k)
		if headers[k] = *v; k == "Authorization" {
			cfg.Auth = ""
		}
	}
	cfg.Headers = headers
	return cfg, nil
}

// withoutCredentials leaves out the variables that look like credentials, and
// their values in url.
func withoutCredentials(env []string, url string) ([]string, string) {
	var kept []string
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if !credentialRE.MatchString(name) || strings.HasPrefix(name, "GIT_CONFIG_KEY_") {
			kept = append(kept, kv)
		} else if len(value) > 3 {
			url = strings.ReplaceAll(url, value, "REDACTED")
		}
	}
	return kept, url
}

// callHelped is a call to a server with a headersHelper: when the server
// refuses its headers the helper runs again, and the call is tried once more.
func (m *Manager) callHelped(ctx context.Context, e *Entry, dir, tool string, args json.RawMessage) (*CallResult, error) {
	for again := false; ; again = true {
		c, key, err := m.connect(ctx, *e, dir)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		client := c.client
		c.mu.Unlock()
		if client == nil {
			return nil, errors.New("the connection was closed")
		}
		res, err := client.CallTool(ctx, tool, args)
		m.lost(ctx, key, c, err)
		var no refusedError
		if again || !errors.As(err, &no) {
			return res, err
		}
	}
}

// lost forgets a connection that failed, so that the next use makes another.
func (m *Manager) lost(ctx context.Context, key string, c *conn, err error) {
	var rpc *rpcError
	if err != nil && !errors.As(err, &rpc) && ctx.Err() == nil {
		m.drop(key, c)
	}
}

// Reconnect closes the connection to the server called name, or forgets that
// it failed, so that the next use connects again. "all" means every server
// that is not connected.
func (m *Manager) Reconnect(entries []Entry, name, dir string) {
	for i := range entries {
		e := &entries[i]
		if name == "all" || name == e.Name {
			m.forget(e, dir, name == "all")
		}
	}
}

func (m *Manager) forget(e *Entry, dir string, failed bool) {
	cfg := e.Config
	cfg.Disabled = false
	cfg, err := cfg.Expanded(m.lookup)
	if err != nil {
		return
	}
	key := e.key(cfg, dir)
	m.mu.Lock()
	c := m.conns[key]
	m.mu.Unlock()
	if c == nil {
		return
	}
	c.mu.Lock()
	keep := failed && c.client != nil
	c.mu.Unlock()
	if !keep {
		m.drop(key, c)
	}
}

func (e *Entry) key(cfg ServerConfig, dir string) string {
	return strings.Join([]string{e.Name, cfg.Hash(), dir, string(e.Scope), e.Root}, "\x00")
}
