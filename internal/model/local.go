package model

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/termtext"
)

// Local is what a look at an address on this computer found.
type Local struct {
	Reachable bool // something accepts connections there
	Detected  bool // and it answered as a model server
	NeedsKey  bool // which wants a key first
	Models    []string
}

const (
	localLookTime = 1500 * time.Millisecond
	localLookSize = 1 << 20
	localNameSize = 200
)

// localHosts are the addresses to try for a base URL on this computer; nil
// for any other. "localhost" is not looked up: that could ask the network.
func localHosts(u *url.URL) []string {
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return []string{"127.0.0.1", "::1"}
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return []string{host}
	}
	return nil
}

// OnThisComputer reports whether LookLocal may look at baseURL.
func OnThisComputer(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && u.Scheme == "http" && localHosts(u) != nil
}

// LookLocal asks an OpenAI-compatible server on this computer for its models.
// Nobody chose that server, and any program may be at its port. So it gets no
// key and no header of the person's, is not followed elsewhere, and has little
// time and room to answer. An address on another computer is not asked.
func LookLocal(ctx context.Context, baseURL string) (found Local) {
	u, err := url.Parse(baseURL)
	if err != nil || !OnThisComputer(baseURL) {
		return found
	}
	u.User = nil
	port := u.Port()
	if port == "" {
		port = "80"
	}
	ctx, cancel := context.WithTimeout(ctx, localLookTime)
	defer cancel()
	var connected atomic.Bool // a dial may outlive the request
	defer func() { found.Reachable = connected.Load() }()
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{ // no proxy
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, _ string) (conn net.Conn, err error) {
				d := net.Dialer{Timeout: localLookTime / 3} // Windows is slow to say no
				for _, host := range localHosts(u) {
					if conn, err = d.DialContext(ctx, network, net.JoinHostPort(host, port)); err == nil {
						connected.Store(true)
						return conn, nil
					}
				}
				return nil, err
			},
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(u.String(), "/")+"/models", nil)
	if err != nil {
		return found
	}
	resp, err := client.Do(req)
	if err != nil {
		return found
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, localLookSize+1))
	if err != nil || len(raw) > localLookSize {
		return found
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		ok := json.Valid(raw)
		found.NeedsKey, found.Detected = ok, ok
		return found
	case http.StatusOK:
	default:
		return found
	}
	var models []ModelInfo
	models, found.Detected, _ = parseModelList(raw)
	for _, m := range models {
		// A name is shown, and sent back as it is: no hidden signs in it.
		if len(m.ID) <= localNameSize && termtext.Printable(m.ID) == m.ID {
			found.Models = append(found.Models, m.ID)
		}
	}
	return found
}
