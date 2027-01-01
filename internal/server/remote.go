package server

// Remote hosts (PRDs 011, 012, 015): the daemon's side of another OnlyBash
// server. remoteHub lists the configured hosts, proxies a client to one of
// them, starts sessions there and mirrors them here (a follower per host
// keeps each mirror current and turns finished turns into notices). It is
// also the side of a host that accepts such sessions:
// POST /v1/remote/spawn and POST /v1/remote/bundles.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/store"
)

// Mirror statuses (core.RemoteRef.Status).
const (
	mirrorRunning     = "running"
	mirrorNeedsInput  = "needs_input"
	mirrorIdle        = "idle"
	mirrorStopped     = "stopped"
	mirrorFailed      = "failed"
	mirrorUnreachable = "unreachable"
)

type remoteHub struct {
	srv *Server
	reg *remote.Registry

	mu        sync.Mutex
	followers map[string]*follower
	readTo    map[string]int64 // mirror + remote task → last event read for messages
	gate      noticeGate       // remote_flood.go
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

func newRemoteHub(s *Server, reg *remote.Registry) *remoteHub {
	ctx, cancel := context.WithCancel(context.Background())
	h := &remoteHub{srv: s, reg: reg, followers: map[string]*follower{}, readTo: map[string]int64{}, ctx: ctx, cancel: cancel}
	h.wg.Add(1)
	go h.reapTunnels()
	return h
}

func (h *remoteHub) close() error {
	h.cancel()
	h.wg.Wait()
	h.gate.close()
	h.reg.Close() // SSH tunnels and shared connections (PRD-013)
	return nil
}

// tunnelReapInterval is how often idle SSH tunnels are looked for.
var tunnelReapInterval = time.Minute

// reapTunnels closes an SSH host's tunnel once it has no mirrored session
// left and has gone unused for remote.IdleAfter (PRD-013).
func (h *remoteHub) reapTunnels() {
	defer h.wg.Done()
	t := time.NewTicker(tunnelReapInterval)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			for _, host := range h.reg.CloseIdle(remote.IdleAfter(), func(host string) bool {
				return len(h.mirrors(h.ctx, host)) > 0
			}) {
				slog.Info("closed idle SSH tunnel", "host", host)
			}
		}
	}
}

// --- hosts ---------------------------------------------------------------

// Hosts implements api.RemoteHosts: every configured host, with its status
// when check is set, which can take a while: each may have to be asked.
func (h *remoteHub) Hosts(ctx context.Context, check bool) any {
	names := h.reg.Names()
	if !check {
		out := make([]client.RemoteHost, len(names))
		for i, name := range names {
			out[i].Name = name
		}
		return out
	}
	out := make([]client.RemoteHost, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = h.describeHost(ctx, name)
		}()
	}
	wg.Wait()
	return out
}

func (h *remoteHub) describeHost(ctx context.Context, name string) client.RemoteHost {
	cfg, _ := h.reg.Config(name)
	chk := h.reg.Check(ctx, name, false)
	_, source, _ := h.reg.Token(name)
	return client.RemoteHost{
		Name: name, URL: stripUserinfo(cfg.URL), SSH: cfg.SSH, Description: cfg.Description,
		Status: chk.Status, Reason: chk.Reason, Version: chk.Version, MachineID: chk.MachineID,
		APIVersion: chk.APIVersion, AllowSpawn: cfg.AllowSpawn, MaxSessions: cfg.MaxSessions,
		Sessions: h.activeMirrors(ctx, name), TokenSource: source,
	}
}

// hostInfos is the model's view of the hosts: names, descriptions and
// status only.
func (h *remoteHub) hostInfos(ctx context.Context, check bool) []runtime.HostInfo {
	var out []runtime.HostInfo
	for _, name := range h.reg.Names() {
		cfg, _ := h.reg.Config(name)
		hi := runtime.HostInfo{Name: name, Description: cfg.Description, AllowSpawn: cfg.AllowSpawn}
		if check {
			chk := h.reg.Check(ctx, name, false)
			hi.Status = chk.Status
			if !chk.Usable() {
				hi.Reason = chk.Reason
			}
		}
		out = append(out, hi)
	}
	return out
}

func stripUserinfo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}

// Proxy implements api.RemoteHosts: the host's API under
// /v1/remote/hosts/{host}/v1/…, with the host's token added here so the
// client never holds it (PRD-015: attach to a remote session).
func (h *remoteHub) Proxy(w http.ResponseWriter, r *http.Request, host, path string) {
	if _, ok := h.reg.Config(host); !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("no remote host %q", host))
		return
	}
	if !strings.HasPrefix(path, "/v1/") {
		writeAPIError(w, http.StatusNotFound, "not_found", "proxy paths start with /v1/")
		return
	}
	err := h.reg.Revive(r.Context(), host)
	var c *client.Client
	if err == nil {
		c, err = h.reg.ClientContext(r.Context(), host) // ctrl+c ends the wait
	}
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, "remote_host", err.Error())
		return
	}
	target, err := url.Parse(c.BaseURL())
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, "remote_host", err.Error())
		return
	}
	tok, _, err := h.reg.Token(host)
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, "remote_host", err.Error())
		return
	}
	tr, err := h.reg.HTTPTransport(r.Context(), host)
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, "remote_host", err.Error())
		return
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = target.Scheme
			pr.Out.URL.Host = target.Host
			pr.Out.URL.Path = strings.TrimRight(target.Path, "/") + path
			pr.Out.URL.RawPath = ""
			pr.Out.Host = target.Host
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("Cookie")
			if tok != "" {
				calls.SetHeader(pr.Out.Header, "Authorization", "Bearer "+tok)
			}
		},
		Transport:     tr,
		FlushInterval: -1, // event streams pass through as they come
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeAPIError(w, http.StatusBadGateway, "remote_host", fmt.Sprintf("host %q: %v", host, err))
		},
	}
	rp.ServeHTTP(w, r)
}

func writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	calls.SetHeader(w.Header(), "Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": msg}})
}

// --- accepting sessions from other hosts ------------------------------------

// remoteSpawnBody is POST /v1/remote/spawn: spawn_session's arguments plus
// who asks.
type remoteSpawnBody struct {
	_              [0]func()
	Prompt         string                  `json:"prompt"`
	Name           string                  `json:"name,omitempty"`
	ProjectDir     string                  `json:"project_dir,omitempty"`
	Model          string                  `json:"model,omitempty"`
	Effort         string                  `json:"effort,omitempty"`
	PermissionMode string                  `json:"permission_mode,omitempty"`
	Isolation      string                  `json:"isolation,omitempty"`
	Workspace      *runtime.SpawnWorkspace `json:"workspace,omitempty"`
	Origin         struct {
		Host       string `json:"host"`
		SessionID  string `json:"session_id"`
		TaskID     string `json:"task_id"`
		ToolCallID string `json:"tool_call_id"`
		// ReadsMessages is sent only to a host that knows it ("messages.back").
		ReadsMessages bool `json:"reads_messages,omitempty"`
	} `json:"origin"`
}

// acceptsSpawn is the error for a session from another host when
// acceptRemoteSpawn is off, here or in the project folder dir. The other host
// is not told about files here; the log is.
func acceptsSpawn(dir string) error {
	on, err := config.ReadSwitches(dir, nil)
	if on.AcceptRemoteSpawn {
		return nil
	}
	why := "settings acceptRemoteSpawn is false"
	if err != nil {
		slog.Warn("a session from another host was refused", "reason", err)
		why = "a settings file here cannot be read; its log says which"
	}
	who := "this host"
	if dir != "" {
		who = "this project"
	}
	return api.NewError(http.StatusForbidden, "spawn_refused", who+" does not accept sessions from other hosts ("+why+")")
}

// AcceptSpawn implements api.RemoteHosts: start a session here, as
// spawn_session does locally, for a run on another host.
func (h *remoteHub) AcceptSpawn(ctx context.Context, raw []byte, key string) (any, error) {
	if err := acceptsSpawn(""); err != nil {
		return nil, err
	}
	if why := h.srv.cannotRun(); why != "" {
		return nil, api.NewError(http.StatusServiceUnavailable, "no_provider", "this host has no model provider that is ready: "+why)
	}
	var body remoteSpawnBody
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return nil, api.NewError(http.StatusBadRequest, "invalid_request", "spawn body: "+err.Error())
	}
	if strings.TrimSpace(body.Prompt) == "" {
		return nil, api.NewError(http.StatusBadRequest, "invalid_request", "prompt is required")
	}
	if of, program := api.ProgramOf(ctx); program { // for its own conversation, whatever it says
		o := &body.Origin
		o.SessionID, o.TaskID, o.ReadsMessages = of, "", false
		if of != "" {
			o.Host = "" // here
		} else if o.Host == "" {
			o.Host = "program"
		}
	} else if body.Origin.Host == "" || body.Origin.SessionID == "" {
		return nil, api.NewError(http.StatusBadRequest, "invalid_request", "origin.host and origin.session_id are required")
	}
	sp := &spawner{exec: h.srv.executor, task: &core.Task{Metadata: map[string]string{}}, session: &core.Session{}}
	origin := core.SpawnOrigin{Host: body.Origin.Host, SessionID: body.Origin.SessionID, TaskID: body.Origin.TaskID, ToolCallID: body.Origin.ToolCallID, ReadsMessages: body.Origin.ReadsMessages}
	find := func() *runtime.SpawnResult { return h.findAccepted(ctx, origin) }
	claim := ""
	if key != "" {
		claim = "remote-spawn:" + key
		// A retry after the first attempt finished: answer with it before
		// cloning anything again.
		if prev := find(); prev != nil {
			return prev, nil
		}
	}
	dir, err := h.prepareWorkspace(ctx, body)
	if err != nil {
		return nil, api.NewError(http.StatusBadRequest, "workspace", err.Error())
	}
	if err := acceptsSpawn(dir); err != nil {
		if ws := body.Workspace; ws != nil && ws.Git != nil && (ws.Git.URL != "" || ws.Git.BundleID != "") {
			_ = os.RemoveAll(dir) // the clone made for it
		}
		return nil, err
	}
	req := runtime.SpawnRequest{
		Prompt: strings.TrimSpace(body.Prompt), Name: body.Name, Model: body.Model, Effort: body.Effort,
		PermissionMode: body.PermissionMode, Isolation: body.Isolation, ToolCallID: body.Origin.ToolCallID,
	}
	how := spawnHow{claimKey: claim, find: find, origin: origin, dir: dir}
	if mode := api.SpeaksAtMost(ctx); mode != "" {
		how.meta = map[string]string{core.MetaSpeaksAtMost: string(mode)}
	}
	res, err := sp.spawnHere(ctx, req, how)
	if err != nil {
		return nil, api.NewError(http.StatusBadRequest, "spawn_failed", err.Error())
	}
	return res, nil
}

func (h *remoteHub) findAccepted(ctx context.Context, o core.SpawnOrigin) *runtime.SpawnResult {
	sessions, err := h.srv.Store.ListSessions(ctx, store.SessionFilter{SpawnedBy: o.SessionID})
	if err != nil {
		return nil
	}
	for _, s := range sessions {
		if s.SpawnedBy == nil || s.SpawnedBy.SessionID != o.SessionID || s.SpawnedBy.Host != o.Host || s.SpawnedBy.ToolCallID != o.ToolCallID {
			continue
		}
		res := &runtime.SpawnResult{SessionID: s.ID, Name: s.Title, Host: "local", ProjectDir: s.Workspace, Status: "started", Existing: true}
		sp := &spawner{exec: h.srv.executor}
		if first := firstTopTask(sp.topTasks(ctx, s.ID)); first != nil {
			res.TaskID = first.ID
		}
		return res
	}
	return nil
}

var unsafeName = lazyregexp.New(`[^A-Za-z0-9._-]+`)

// prepareWorkspace is the folder a session for another host works in: an
// existing folder, a fresh clone of a URL, or a clone of a bundle the
// caller uploaded.
func (h *remoteHub) prepareWorkspace(ctx context.Context, body remoteSpawnBody) (string, error) {
	ws := body.Workspace
	if ws != nil && ws.Git != nil && (ws.Git.URL != "" || ws.Git.BundleID != "") {
		root, err := h.srv.DataDir()
		if err != nil {
			return "", err
		}
		slug := unsafeName.ReplaceAllString(strings.TrimSpace(body.Name), "-")
		if slug == "" {
			slug = "session"
		}
		dest := filepath.Join(root, "workspaces", slug+"-"+randomHex(4))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		src := ws.Git.URL
		if ws.Git.BundleID != "" {
			if !regexp.MustCompile(`^[a-f0-9]{16,64}$`).MatchString(ws.Git.BundleID) {
				return "", errors.New("bad bundle_id")
			}
			src = filepath.Join(root, "bundles", ws.Git.BundleID+".bundle")
			if _, err := os.Stat(src); err != nil {
				return "", errs.Errorf("bundle %s not found on this host", ws.Git.BundleID)
			}
		}
		cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		clone := exec.CommandContext(cctx, "git", "clone", "--quiet", "--", src, dest)
		sandbox.KillAll(clone)
		if out, err := clone.CombinedOutput(); err != nil {
			_ = os.RemoveAll(dest) // a git that is killed leaves what it has
			return "", errs.Errorf("git clone: %v: %s", err, strings.TrimSpace(string(out)))
		}
		if ref := strings.TrimSpace(ws.Git.Ref); ref != "" {
			if strings.HasPrefix(ref, "-") {
				return "", errs.Errorf("bad ref %q", ref)
			}
			if out, err := exec.CommandContext(cctx, "git", "-C", dest, "checkout", "--quiet", ref).CombinedOutput(); err != nil {
				return "", errs.Errorf("git checkout %s: %v: %s", ref, err, strings.TrimSpace(string(out)))
			}
		}
		return dest, nil
	}
	dir := body.ProjectDir
	if ws != nil && ws.Dir != "" {
		dir = ws.Dir
	}
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("no folder: give workspace.dir (an existing folder on this host), a git url, or set defaultProjectDir for this host")
	}
	sp := &spawner{exec: h.srv.executor, task: &core.Task{Metadata: map[string]string{}}, session: &core.Session{}}
	return sp.resolveDir(dir)
}

// AcceptBundle implements api.RemoteHosts: keep a git bundle another host
// sent for a from_local workspace.
func (h *remoteHub) AcceptBundle(ctx context.Context, body io.Reader) (string, error) {
	if err := acceptsSpawn(""); err != nil {
		return "", err
	}
	root, err := h.srv.DataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "bundles")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	id := randomHex(16)
	path := filepath.Join(dir, id+".bundle")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, cerr := io.Copy(f, body)
	if err := f.Close(); cerr == nil {
		cerr = err
	}
	if cerr != nil {
		_ = os.Remove(path)
		var mbe *http.MaxBytesError
		if errors.As(cerr, &mbe) {
			return "", api.NewError(http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("bundle larger than %d bytes", mbe.Limit))
		}
		return "", cerr
	}
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(cctx, "git", "bundle", "list-heads", path).CombinedOutput(); err != nil {
		_ = os.Remove(path)
		return "", api.NewError(http.StatusBadRequest, "bad_bundle", "not a git bundle: "+strings.TrimSpace(string(out)))
	}
	return id, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// DeleteOnHost implements api.RemoteHosts: delete a mirrored session on its
// host too.
func (h *remoteHub) DeleteOnHost(ctx context.Context, mirrorID string) error {
	m, err := h.srv.Store.GetSession(ctx, mirrorID)
	if err != nil {
		return err
	}
	if m.Remote == nil {
		return api.NewError(http.StatusBadRequest, "invalid_request", mirrorID+" is not a session on another host")
	}
	c, _, err := h.reg.Usable(ctx, m.Remote.Host, false)
	if err != nil {
		return api.NewError(http.StatusBadGateway, "remote_host", err.Error())
	}
	if err := c.DeleteSession(ctx, m.Remote.SessionID); err != nil && !client.IsNotFound(err) {
		return api.NewError(http.StatusBadGateway, "remote_host", err.Error())
	}
	return nil
}

// --- mirrors ---------------------------------------------------------------

// mirrors are this daemon's mirrors of sessions on host ("" = every host).
func (h *remoteHub) mirrors(ctx context.Context, host string) []*core.Session {
	all, err := h.srv.Store.ListSessions(ctx, store.SessionFilter{})
	if err != nil {
		return nil
	}
	var out []*core.Session
	for _, s := range all {
		if s.Remote != nil && (host == "" || s.Remote.Host == host) {
			out = append(out, s)
		}
	}
	return out
}

func (h *remoteHub) activeMirrors(ctx context.Context, host string) int {
	n := 0
	for _, m := range h.mirrors(ctx, host) {
		if st := m.Remote.Status; st == mirrorRunning || st == mirrorNeedsInput {
			n++
		}
	}
	return n
}

// updateMirror applies change to the stored mirror, retrying on a
// concurrent update, and announces it to clients.
func (h *remoteHub) updateMirror(ctx context.Context, id string, change func(*core.Session) bool) (*core.Session, error) {
	for range 5 {
		m, err := h.srv.Store.GetSession(ctx, id)
		if err != nil {
			return nil, err
		}
		if m.Remote == nil {
			return nil, errs.Errorf("%s is not a mirror", id)
		}
		if !change(m) {
			return m, nil
		}
		m.UpdatedAt = core.Now()
		m.Remote.UpdatedAt = m.UpdatedAt
		err = h.srv.Store.UpdateSession(ctx, m, m.Version)
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if h.srv.executor != nil && h.srv.executor.onChange != nil {
			h.srv.executor.onChange(api.Notification{Type: "session.changed", SessionID: m.ID})
		}
		return m, nil
	}
	return nil, errs.Errorf("update mirror %s: too many concurrent updates", id)
}

// parseMirrorRef splits "host:rest" when host is a configured host.
func (h *remoteHub) parseMirrorRef(ref string) (host, rest string, ok bool) {
	i := strings.Index(ref, ":")
	if i <= 0 {
		return "", "", false
	}
	host, rest = ref[:i], ref[i+1:]
	if _, known := h.reg.Config(host); !known {
		return "", "", false
	}
	return host, rest, rest != ""
}

// findMirror resolves "host:name|id" among this daemon's mirrors.
func (h *remoteHub) findMirror(ctx context.Context, ref string) (*core.Session, error) {
	host, rest, ok := h.parseMirrorRef(ref)
	if !ok {
		return nil, store.ErrNotFound
	}
	want := strings.ToLower(rest)
	var hits []*core.Session
	for _, m := range h.mirrors(ctx, host) {
		if strings.ToLower(m.Remote.SessionID) == want || strings.ToLower(m.ID) == strings.ToLower(ref) {
			return m, nil
		}
		if strings.ToLower(m.Title) == want {
			hits = append(hits, m)
		}
	}
	if len(hits) == 0 {
		for _, m := range h.mirrors(ctx, host) {
			if m.Title != "" && strings.HasPrefix(strings.ToLower(m.Title), want) {
				hits = append(hits, m)
			}
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return nil, errs.Errorf("no session %q on %s among the sessions started from here: %w", rest, host, store.ErrNotFound)
	}
	return nil, errs.Errorf("%q names %d sessions on %s; use the id", rest, len(hits), host)
}

func logMirror(msg string, m *core.Session, err error) {
	slog.Warn(msg, "session_id", m.ID, "host", m.Remote.Host, "err", err)
}

func apiSessionChanged(id string) api.Notification {
	return api.Notification{Type: "session.changed", SessionID: id}
}
