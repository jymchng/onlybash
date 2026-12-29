package web

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// Served is a server of the browser UI that was started.
type Served struct {
	Address string `json:"address"`         // what people open
	Listen  string `json:"listen"`          // host:port it listens on
	TLS     bool   `json:"tls,omitempty"`   // with a certificate of its own
	Proxy   bool   `json:"proxy,omitempty"` // behind a proxy that does the TLS
}

// How says from where s can be reached.
func (s *Served) How() string {
	host, _, _ := net.SplitHostPort(s.Listen)
	switch {
	case s.Proxy && loopback(host):
		return "through the proxy on this computer"
	case s.Proxy:
		return "through the proxy; it listens at " + s.Listen + " without TLS, so only the proxy should reach that"
	case loopback(host):
		return "from this computer only"
	}
	return "from other computers too, over TLS"
}

// Serving notes that s was started.
func (d *Devices) Serving(s Served) error {
	return d.change(func(f *devicesFile, _ time.Time) error {
		f.Servers = append(slices.DeleteFunc(f.Servers, func(o Served) bool { return o.Listen == s.Listen }), s)
		if n := len(f.Servers); n > 20 { // of programs that were killed
			f.Servers = f.Servers[n-20:]
		}
		return nil
	})
}

// Ended notes that s ended.
func (d *Devices) Ended(s Served) error {
	return d.change(func(f *devicesFile, _ time.Time) error {
		f.Servers = slices.DeleteFunc(f.Servers, func(o Served) bool { return o == s })
		return nil
	})
}

// Running is the servers that answer, the one started last first. One that was
// killed is still in the file, but does not answer.
func (d *Devices) Running(ctx context.Context) ([]Served, error) {
	d.mu.Lock()
	err := d.load()
	all := slices.Clone(d.file.Servers)
	d.mu.Unlock()
	slices.Reverse(all)
	return slices.DeleteFunc(all, func(s Served) bool { return !s.answers(ctx) }), err
}

// answers asks the server itself, at the address where it listens on this
// computer, and not through a proxy or the network.
func (s *Served) answers(ctx context.Context) bool {
	open, err := url.Parse(s.Address)
	host, port, lerr := net.SplitHostPort(s.Listen)
	if err != nil || lerr != nil {
		return false
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
		if ip != nil && ip.To4() == nil {
			host = "::1"
		}
	}
	scheme := "http"
	if s.TLS {
		scheme = "https"
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+net.JoinHostPort(host, port)+"/web/me", http.NoBody)
	if err != nil {
		return false
	}
	req.Host = open.Host
	// Only whether it is there: nothing secret is sent, so its certificate,
	// which has the name that others use, is not checked.
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true} //nolint:gosec
	resp, err := (&http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var in struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&in) == nil && in.Error.Code == "signed_out"
}
