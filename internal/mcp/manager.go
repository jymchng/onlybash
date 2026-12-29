package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/skills"
)

// Server states reported by Status.
const (
	StateConnected     = "connected"
	StateFailed        = "failed"
	StateNeedsApproval = "needs-approval"
	StateDisabled      = "disabled"
	StateBlocked       = "blocked" // by the settings; Error says which
	StateIdle          = "idle"    // starts with the agent whose file has it
)

// retryAfter is how long a failed server is left alone before the next run
// tries it again, so a broken entry does not slow every turn.
const retryAfter = 30 * time.Second

// firstWait is before the second try to reach a server; it doubles twice.
var firstWait = 250 * time.Millisecond

// Status describes one configured server.
type Status struct {
	Name      string `json:"name"`
	Scope     Scope  `json:"scope"`
	Managed   bool   `json:"-"` // of the managed settings
	Transport string `json:"transport"`
	Target    string `json:"target"` // command line or URL
	State     string `json:"state"`
	Error     string `json:"error,omitempty"`
	// Why is Error for the model: OnlyBash's own words, none of the server's.
	Why   string   `json:"-"`
	Tools []string `json:"tools,omitempty"`
	// ToolProblems says why a model does not get some tools.
	ToolProblems []string `json:"tool_problems,omitempty"`
	// LeftOut are the tools that no model gets, by their names.
	LeftOut  []string `json:"-"`
	Server   string   `json:"server_info,omitempty"`
	Protocol string   `json:"protocol,omitempty"` // the MCP revision spoken with it
	Source   string   `json:"source,omitempty"`
	// HeadersHelper and Cwd are as configured.
	HeadersHelper string `json:"headers_helper,omitempty"`
	Cwd           string `json:"cwd,omitempty"`
	// Retrying reports a failed server that is still tried in the background.
	Retrying bool `json:"retrying,omitempty"`
	// OAuth reports that the server signs in with OAuth; SignedIn reports
	// that a token is stored. Neither ever carries the token itself.
	OAuth    bool `json:"oauth,omitempty"`
	SignedIn bool `json:"signed_in,omitempty"`
	// ToolLoading is on-demand for a server so configured, else empty.
	ToolLoading string `json:"tool_loading,omitempty"`
	// ApprovalHash is what an approval of this project server covers.
	ApprovalHash string `json:"approval_hash,omitempty"`
	// Whole is all that a server waiting for an approval would be started
	// with, as JSON.
	Whole string `json:"whole,omitempty"`
	// Unpinned names packages a project server downloads without an exact
	// version, which an approval does not cover.
	Unpinned []string `json:"unpinned,omitempty"`
	// Unset names the variables of the entry that have no value and no default.
	Unset []string `json:"unset,omitempty"`
	// HeldBack names those that a remote server does not get by their name.
	HeldBack []string `json:"held_back,omitempty"`
	// TimeoutNote says that the "timeout" of the entry does not count.
	TimeoutNote string `json:"timeout_note,omitempty"`
	// Invalid reports an entry that names no server that can be started.
	Invalid bool `json:"-"`
	// Resources and Prompts are what a person can mention and run.
	Resources []Resource `json:"resources,omitempty"`
	Prompts   []Prompt   `json:"prompts,omitempty"`
	// Skills are the server's, and SkillProblems says why some are left out.
	Skills        []skills.Skill `json:"skills,omitempty"`
	SkillProblems []string       `json:"skill_problems,omitempty"`
	// Live is the connected server.
	Live *Live `json:"-"`
}

// BoundTool is a server tool ready for a run.
type BoundTool struct {
	// Name is the model-facing name (mcp__server__tool).
	Name   string
	Server string
	Tool   Tool
	// Loading is LoadEager, LoadOnDemand, or "" when the run decides.
	Loading string
	// Ambiguous is set when another tool has the same Name (and was left
	// out): two raw names became equal once made safe.
	Ambiguous bool
	config    *ServerConfig
	call      func(ctx context.Context, args json.RawMessage) (*CallResult, error)
}

// Manager keeps one connection per configured server and hands out their
// tools. Connections live across runs and close with the manager. It is safe
// for concurrent use; tests and multiple servers each build their own.
type Manager struct {
	// ClientVersion is sent in initialize.
	ClientVersion string
	// Timeout bounds a server's start-up (default MCP_TIMEOUT ms, or 30s).
	Timeout time.Duration
	// Lookup resolves ${VAR}; nil uses the process environment.
	Lookup func(string) (string, bool)
	// Home is the OnlyBash home, where mcp-auth.json (OAuth tokens) lives;
	// empty uses config.Home().
	Home string

	mu    sync.Mutex
	conns map[string]*conn
	late  map[string]bool // see Soon
	back  map[string]*comeback
	over  bool // closed
	// signIns are the questions to sign in, by the server's name.
	signIns map[string]*signIn
}

type conn struct {
	stop     atomic.Pointer[context.CancelFunc] // ends the attempt to connect, which holds mu
	began    atomic.Pointer[time.Time]          // and its start
	mu       sync.Mutex
	closed   bool
	client   *Client
	tools    []Tool
	live     Live // without lost
	err      error
	failedAt time.Time
	holders  map[string]bool // see Manager.Leave
}

func (m *Manager) timeout() time.Duration {
	if m.Timeout > 0 {
		return m.Timeout
	}
	if ms, ok := envvar.Int("MCP_TIMEOUT"); ok && ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return 30 * time.Second
}

func (m *Manager) lookup(k string) (string, bool) {
	if m.Lookup != nil {
		return m.Lookup(k)
	}
	return os.LookupEnv(k)
}

// Tools connects every startable entry (in parallel) and returns their
// tools plus a status per entry. dir is the project directory stdio servers
// run in. A server that fails is reported, never fatal.
func (m *Manager) Tools(ctx context.Context, entries []Entry, dir string) ([]BoundTool, []Status) {
	return m.tools(ctx, entries, dir, func(int) bool { return false })
}

// tools is Tools without waiting for the entries that are late.
func (m *Manager) tools(ctx context.Context, entries []Entry, dir string, late func(int) bool) ([]BoundTool, []Status) {
	statuses := make([]Status, len(entries))
	bound := make([][]BoundTool, len(entries))
	var wg sync.WaitGroup
	for i, e := range entries {
		st := Status{Name: e.Name, Scope: e.Scope, Managed: e.Managed, Transport: e.Config.Transport(), Target: target(e.Readable()), Source: e.Source, ApprovalHash: e.ApprovalHash,
			HeadersHelper: e.Config.HeadersHelper, Cwd: e.hide(e.Config.Cwd)}
		if e.Scope == ScopeProject {
			st.Unpinned = e.Config.Unpinned()
		}
		if !e.Config.Disabled {
			_, st.Unset = e.Config.Expanded(m.lookup)
			st.HeldBack = e.Config.HeldBack(m.lookup)
		}
		st.TimeoutNote = e.Config.TimeoutNote()
		if e.Config.OnDemand() {
			st.ToolLoading = LoadOnDemand
		}
		if e.Config.OAuthEnabled() {
			st.OAuth = true
			full, _ := e.Config.Expanded(m.lookup)
			st.SignedIn = m.signedInAt(e.Name, e.Config.URL, full.URL)
		}
		if e.NeedsApproval { // also one that is off: it can be approved
			st.Whole = whole(e.Readable())
		}
		switch {
		case e.Blocked != "":
			st.State, st.Error = StateBlocked, e.Blocked
			m.forget(&entries[i], dir, false)
		case e.Config.Disabled:
			st.State = StateDisabled
			m.forget(&entries[i], dir, false)
		case e.NeedsApproval:
			st.State, st.Error = StateNeedsApproval, e.Reason
		case e.Agent != "":
			st.State = StateIdle
		case late(i):
			st.State = StateStarting
		}
		st.Invalid = e.Config.Validate() != nil
		statuses[i] = st
		if st.State != "" {
			continue
		}
		wg.Add(1)
		go func(i int, e Entry) {
			defer wg.Done()
			c, key, err := m.connect(ctx, e, dir)
			if err != nil {
				statuses[i].State, statuses[i].Error, statuses[i].Why = StateFailed, plainText(e.hide(err.Error())), reason(err)
				statuses[i].Retrying = m.retrying(key)
				return
			}
			c.mu.Lock()
			if c.client != nil && c.client.setRoots(ctx) && !c.client.modern.Load() {
				_ = c.client.t.notify(ctx, "notifications/roots/list_changed", nil)
			}
			late := m.reread(ctx, &e, c)
			tools, client, live := c.tools, c.client, c.live
			var leftOut []string
			if client != nil {
				leftOut = client.LeftOut()
			}
			c.mu.Unlock()
			if late != nil {
				statuses[i].State, statuses[i].Error, statuses[i].Why = StateFailed, late.Error(), reason(late)
				return
			}
			if client == nil {
				statuses[i].State, statuses[i].Error, statuses[i].Why = StateFailed, "the connection was closed", "the connection was closed"
				return
			}
			live.lost = func(ctx context.Context, err error) { m.lost(ctx, &e, dir, key, c, err) }
			statuses[i].Skills, statuses[i].SkillProblems = live.offeredSkills(&e), live.problems
			statuses[i].Live, statuses[i].Prompts = &live, live.Prompts
			for _, r := range live.Resources {
				if Mentionable(r.URI) {
					statuses[i].Resources = append(statuses[i].Resources, r)
				}
			}
			for _, p := range leftOut {
				if name, _, ok := strings.Cut(p, ": "); ok { // else it has none
					statuses[i].LeftOut = append(statuses[i].LeftOut, SafeName(name))
				}
			}
			for _, p := range append(slices.Clone(leftOut), toolProblems(&e, tools)...) {
				statuses[i].ToolProblems = append(statuses[i].ToolProblems, plainText(e.hide(p)))
			}
			statuses[i].State = StateConnected
			statuses[i].Protocol = oneLine(client.Protocol)
			if client.ServerName != "" {
				statuses[i].Server = client.ServerName + " " + client.ServerVersion
			}
			for _, t := range tools {
				t := t
				statuses[i].Tools = append(statuses[i].Tools, t.Name)
				bound[i] = append(bound[i], BoundTool{
					Name: ToolName(e.Name, t.Name), Server: e.Name, Tool: t, Loading: e.loading(&t), config: &e.Config,
					call: func(ctx context.Context, args json.RawMessage) (*CallResult, error) {
						call := func() (*CallResult, error) {
							res, err := client.CallTool(ctx, t.Name, args)
							live.lost(ctx, err)
							return res, err
						}
						var res *CallResult
						var err error
						switch {
						case e.Config.HeadersHelper != "":
							res, err = m.callHelped(ctx, &e, dir, t.Name, args)
						case e.Config.OAuthEnabled():
							res, err = m.callSigned(ctx, &e, dir, t.Name, args, call)
						default:
							res, err = call()
						}
						res, err = m.again(ctx, &e, dir, &t, args, res, err)
						if err != nil && len(e.Secrets) > 0 { // it can name the address
							err = shownError{err, plainText(e.hide(err.Error()))}
						}
						return res, err
					},
				})
			}
		}(i, e)
	}
	wg.Wait()
	var out []BoundTool
	seen := map[string]int{}
	for _, b := range bound {
		for _, t := range b {
			i, dup := seen[t.Name]
			if !dup {
				seen[t.Name] = len(out)
				out = append(out, t)
			} else if out[i].Tool.Name != t.Tool.Name || out[i].Server != t.Server {
				out[i].Ambiguous = true
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, statuses
}

// connect returns a live connection for e, starting it if needed.
func (m *Manager) connect(ctx context.Context, e Entry, dir string) (*conn, string, error) {
	cfg, _ := e.Config.Expanded(m.lookup)
	key := e.key(cfg, dir)
	m.mu.Lock()
	if m.over {
		m.mu.Unlock()
		return nil, key, errOver
	}
	if m.conns == nil {
		m.conns = map[string]*conn{}
	}
	c := m.conns[key]
	if c == nil {
		c = &conn{}
		m.conns[key] = c
	}
	c.hold(e.Holder)
	m.mu.Unlock()

	if err := c.lock(ctx); err != nil {
		return nil, key, err
	}
	defer c.mu.Unlock()
	if c.closed { // while this one waited for it
		if e.Holder == "" {
			return m.connect(ctx, e, dir)
		}
		return nil, key, errOver // whom it was for has left
	}
	if c.client != nil && c.client.gone() {
		c.client = nil
	}
	if c.client != nil {
		return c, key, nil
	}
	if c.err != nil && time.Since(c.failedAt) < retryAfter {
		return nil, key, c.err
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.starts(cancel)
	cctx, ready := context.WithTimeout(sctx, m.timeout())
	defer ready()
	if m.dropped(key, c) { // before it could be stopped
		return nil, key, errOver
	}
	cfg, err := e.withHelper(cctx, cfg, dir, m.home())
	if err != nil {
		err = newGiven(cfg).from(err)
		c.err, c.failedAt = err, time.Now()
		return nil, key, err
	}
	var token TokenSource
	if cfg.OAuthEnabled() {
		token = NewTokenSource(cctx, m.home(), e.Name, e.Config.SignIn(m.home(), e.Name), cfg.URL)
	}
	cfg.Env = projectEnv(cfg.Env, dir)
	client, err := ConnectWithToken(cctx, cfg, e.workdir(dir), m.ClientVersion, token)
	for wait := firstWait; wait <= 4*firstWait && ctx.Value(oneTryKey{}) == nil && passing(err) && pause(cctx, wait); wait *= 2 {
		client, err = ConnectWithToken(cctx, cfg, e.workdir(dir), m.ClientVersion, token)
	}
	if err == nil {
		var tools []Tool
		limit := m.requestLimit(&cfg)
		err = withinLimit(sctx, "tools/list", limit, func(ctx context.Context) (err error) {
			tools, err = client.ListTools(ctx)
			return err
		})
		if err != nil {
			_ = client.Close()
		} else {
			c.client, c.tools, c.err = client, tools, nil
			c.live = m.live(sctx, e.Name, client, limit)
			m.watch(ctx, &e, dir, key, c, client)
			m.setLate(key, false)
			return c, key, nil
		}
	}
	why := reason(err)
	if errors.Is(err, context.DeadlineExceeded) && !errors.As(err, new(reasonedError)) {
		err = errSlowStart
		m.setLate(key, true)
	}
	if errors.Is(err, ErrSignInAgain) {
		err = errs.Errorf("needs sign-in: run `onlybash mcp login %s` (or /mcp → Sign in)", e.Name)
	}
	err = reasonedError{err, why}
	if ctx.Err() == nil { // else it was interrupted, which says nothing of the server
		c.err, c.failedAt = err, time.Now()
	}
	return nil, key, err
}

func (m *Manager) live(ctx context.Context, name string, client *Client, limit time.Duration) Live {
	l := Live{Name: name, Reads: client.has["resources"] != nil, client: client, timeout: limit}
	l.Resources, l.Prompts = client.offers(ctx)
	l.skills, l.problems = client.listSkills(ctx)
	return l
}

// reread reads the lists again that the server said it changed. If that fails
// they stay as they were, until the next change, but a server that does not
// answer in time counts as failed.
func (m *Manager) reread(ctx context.Context, e *Entry, c *conn) error {
	if c.client == nil || !c.client.changed.Swap(false) {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.starts(cancel)
	var tools []Tool
	limit := m.requestLimit(&e.Config)
	err := withinLimit(ctx, "tools/list", limit, func(ctx context.Context) (err error) {
		tools, err = c.client.ListTools(ctx)
		return err
	})
	if err == nil {
		c.tools, c.live = tools, m.live(ctx, e.Name, c.client, limit)
	} else if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		client := c.client
		go func() { _ = client.Close() }() // a hanging server can take its time for that too
		c.client, c.err, c.failedAt = nil, err, time.Now()
		return err
	}
	return nil
}

// lost forgets a connection that failed, so that the next use makes another,
// or the tries in the background.
func (m *Manager) lost(ctx context.Context, e *Entry, dir, key string, c *conn, err error) {
	var rpc *rpcError
	var fault faultError
	if err != nil && !errors.As(err, &fault) && (!errors.As(err, &rpc) || rpc.Code == codeVersion) && ctx.Err() == nil {
		m.retire(key, c)
		m.comeBack(ctx, e, dir, key)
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
	cfg, _ = cfg.Expanded(m.lookup)
	key := e.key(cfg, dir)
	m.stopComeback(key)
	m.mu.Lock()
	c := m.conns[key]
	m.mu.Unlock()
	if c == nil {
		return
	}
	keep := false
	if c.mu.TryLock() { // else it is connecting: begin again
		keep = failed && c.client != nil
		c.mu.Unlock()
	}
	if !keep {
		m.drop(key, c)
	}
}

func (e *Entry) key(cfg ServerConfig, dir string) string {
	key := e.Name + "\x00" + cfg.Hash() + "\x00" + dir + "\x00" + string(e.Scope) + "\x00" + e.Root
	if e.Holder != "" { // agents share theirs with agents only
		key += "\x00agent"
	}
	return key
}

var errSlowStart = errors.New("timed out starting the server (raise MCP_TIMEOUT, in ms)")

// dropped reports whether c is no longer the connection of key.
func (m *Manager) dropped(key string, c *conn) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conns[key] != c
}

// drop forgets a broken connection.
func (m *Manager) drop(key string, c *conn) {
	m.mu.Lock()
	if m.conns[key] == c {
		delete(m.conns, key)
	}
	m.mu.Unlock()
	c.close()
}

// retire is drop for a connection that one call found lost, or refused. Over
// Streamable HTTP every request stands for itself, so the calls that are under
// way are not ended with it: it is closed after them.
func (m *Manager) retire(key string, c *conn) {
	client := c.current()
	if client == nil || client.calls.Load() == 0 {
		m.drop(key, c)
		return
	}
	if _, ok := client.t.(*httpTransport); !ok {
		m.drop(key, c)
		return
	}
	m.mu.Lock()
	if m.conns[key] == c {
		delete(m.conns, key)
	}
	m.mu.Unlock()
	go func() {
		for client.calls.Load() > 0 && !m.closed() {
			time.Sleep(50 * time.Millisecond)
		}
		c.close()
	}()
}

// current is the client of c, nil when it has none or connects.
func (c *conn) current() *Client {
	if !c.mu.TryLock() {
		return nil
	}
	defer c.mu.Unlock()
	return c.client
}

func (m *Manager) closed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.over
}

// Close stops every server.
func (m *Manager) Close() error {
	m.mu.Lock()
	conns := m.conns
	m.conns, m.over = nil, true
	for _, b := range m.back {
		b.stop()
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func(c *conn) {
			defer wg.Done()
			c.close()
		}(c)
	}
	wg.Wait()
	return nil
}

// shownError is an error with another text.
type shownError struct {
	error
	text string
}

func (e shownError) Error() string { return e.text }
func (e shownError) Unwrap() error { return e.error }

// whole is c as JSON that is easy to read.
func whole(c ServerConfig) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(c)
	return strings.TrimSpace(b.String())
}

// target is a one-line description of where a server runs.
func target(c ServerConfig) string {
	if c.Transport() == TypeStdio {
		s := c.Command
		for _, a := range c.Args {
			s += " " + a
		}
		return s
	}
	return c.URL
}

// home is where OAuth tokens live; empty falls back to the OnlyBash home.
func (m *Manager) home() string {
	if m.Home != "" {
		return m.Home
	}
	return onlybashHome()
}

// onlybashHome is the OnlyBash home for token storage, honouring the same
// environment overrides as config.Home (which this package cannot import).
func onlybashHome() string {
	for _, k := range []string{"ONLYBASH_HOME", "ONLYBASH_CONFIG_DIR"} {
		if h := os.Getenv(k); h != "" {
			return h
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".onlybash")
	}
	return ".onlybash"
}

// NoCommand is what to tell of a server whose command starts with a flag, as
// "mcp add NAME -- COMMAND" stored it up to 0.8.178; nil for any other.
func NoCommand(command string) error {
	if !strings.HasPrefix(command, "-") {
		return nil
	}
	flag, _, _ := strings.Cut(command, " ")
	return errs.Errorf("its command is stored as %q, which is a flag: remove it and add it again with onlybash mcp add NAME -- COMMAND [ARGS...]", flag)
}
