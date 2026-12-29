package client

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// RemoteHost is one entry of GET /v1/remote/hosts (PRD-011): no URL secret,
// never a token.
type RemoteHost struct {
	_           [0]func()
	Name        string `json:"name"`
	URL         string `json:"url,omitempty"`
	SSH         string `json:"ssh,omitempty"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
	Version     string `json:"version,omitempty"`
	MachineID   string `json:"machine_id,omitempty"`
	APIVersion  int    `json:"api_version,omitempty"`
	AllowSpawn  bool   `json:"allow_spawn"`
	MaxSessions int    `json:"max_sessions,omitempty"`
	Sessions    int    `json:"sessions"`
	TokenSource string `json:"token_source,omitempty"`
}

// RemoteHosts lists the hosts the daemon may reach.
func (c *Client) RemoteHosts(ctx context.Context) ([]RemoteHost, error) {
	var out struct {
		Hosts []RemoteHost `json:"hosts"`
	}
	if err := c.do(ctx, "GET", "/v1/remote/hosts", nil, &out); err != nil {
		return nil, err
	}
	return out.Hosts, nil
}

// RemoteHostNames is the names of the hosts, without asking the hosts.
func (c *Client) RemoteHostNames(ctx context.Context) ([]string, error) {
	var out struct {
		Hosts []RemoteHost `json:"hosts"`
	}
	if err := c.do(ctx, "GET", "/v1/remote/hosts?check=false", nil, &out); err != nil {
		return nil, err
	}
	names := make([]string, len(out.Hosts))
	for i, h := range out.Hosts {
		names[i] = h.Name
	}
	return names, nil
}

// RemoteSpawn asks this server to start a session for another host
// (POST /v1/remote/spawn, PRD-012). body and the answer are JSON objects.
func (c *Client) RemoteSpawn(ctx context.Context, body any, idempotencyKey string, out any) error {
	req, err := c.newJSONRequest(ctx, "POST", "/v1/remote/spawn", body)
	if err != nil {
		return err
	}
	if idempotencyKey != "" {
		calls.SetHeader(req.Header, "Idempotency-Key", idempotencyKey)
	}
	return c.send(req, out)
}

// UploadBundle sends a git bundle (POST /v1/remote/bundles) and returns
// its id on the server.
func (c *Client) UploadBundle(ctx context.Context, r io.Reader, size int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL()+"/v1/remote/bundles", r)
	if err != nil {
		return "", err
	}
	req.ContentLength = size
	calls.SetHeader(req.Header, "Content-Type", "application/octet-stream")
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	hc := *c.http
	hc.Timeout = 30 * time.Minute
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", decodeError(resp)
	}
	var out struct {
		BundleID string `json:"bundle_id"`
	}
	if err := json.NewDecoder(c.answer(resp.Body)).Decode(&out); err != nil {
		return "", errs.Errorf("decode bundle answer: %w", err)
	}
	return out.BundleID, nil
}

// Rebase is a copy of c whose requests go to c's base URL plus prefix, with
// the same token and transport: Rebase("/v1/remote/hosts/box") talks to the
// host "box" through the daemon's proxy (PRD-015).
func (c *Client) Rebase(prefix string) *Client {
	cp := *c
	cp.prefix = strings.TrimRight(c.prefix, "/") + prefix
	return &cp
}

// OnThisComputer is the client of the daemon that c reaches its host through.
func (c *Client) OnThisComputer() *Client {
	cp := *c
	cp.prefix, _, _ = strings.Cut(c.prefix, "/v1/remote/hosts/")
	return &cp
}

// RemoteHost is the host a Rebase client talks to, "" for the daemon itself.
func (c *Client) RemoteHost() string {
	_, after, _ := strings.Cut(c.prefix, "/v1/remote/hosts/")
	host, _ := url.PathUnescape(after)
	return host
}

// DeleteSessionOnHost deletes a mirrored session here and on its host.
func (c *Client) DeleteSessionOnHost(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/sessions/"+url.PathEscape(id)+"?on_host=true", nil, nil)
}

// UnixHTTPClient is an HTTP client that reaches a server listening on the
// Unix socket at path, whatever host a request names: an SSH host's
// tunnelled API (PRD-013). timeout 0 means none.
func UnixHTTPClient(path string, timeout time.Duration) *http.Client {
	return &http.Client{Transport: UnixTransport(path), Timeout: timeout}
}

// UnixTransport is UnixHTTPClient's transport.
func UnixTransport(path string) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}
	return tr
}
