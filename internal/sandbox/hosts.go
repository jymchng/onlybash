package sandbox

// The proxy that sandboxed commands reach the network through when hosts are
// allowed one by one. A command has a network of its own with nothing in it
// but this proxy's address: the helper listens there and hands the socket to
// the server, which accepts on it, asks Hosts and makes the connection.

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// Hosts decides where sandboxed commands may connect to. named says that an
// entry names host itself, which an address on this computer needs. The error
// is what the command is told.
type Hosts func(host string, port uint16) (named bool, err error)

// proxyAddr is the proxy in the command's own network.
const proxyAddr = "127.0.0.1:3128"

// proxyEnv points programs to it. They reach their own servers directly.
func proxyEnv() []string {
	out := []string{}
	for _, n := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		out = append(out, n+"=http://"+proxyAddr, strings.ToLower(n)+"=http://"+proxyAddr)
	}
	return append(out, "NO_PROXY=localhost,127.0.0.1,::1", "no_proxy=localhost,127.0.0.1,::1")
}

func isProxyVar(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	return strings.HasSuffix(strings.ToUpper(name), "_PROXY")
}

// proxy serves one command.
type proxy struct {
	hosts  Hosts
	server *http.Server
	direct *http.Transport
	via    *http.Transport // through this program's own proxy

	mu      sync.Mutex
	refused []string
	tunnels map[net.Conn]bool
	closed  bool
}

func newProxy(hosts Hosts) *proxy {
	p := &proxy{hosts: hosts, tunnels: map[net.Conn]bool{}}
	p.direct = &http.Transport{DialContext: p.dial, DisableCompression: true, IdleConnTimeout: 30 * time.Second}
	p.via = &http.Transport{Proxy: http.ProxyFromEnvironment, DisableCompression: true, IdleConnTimeout: 30 * time.Second}
	p.server = &http.Server{Handler: p, ReadHeaderTimeout: 30 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	return p
}

func (p *proxy) serve(ln net.Listener) { _ = p.server.Serve(ln) }

func (p *proxy) close() {
	_ = p.server.Close()
	p.direct.CloseIdleConnections()
	p.via.CloseIdleConnections()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for c := range p.tunnels {
		_ = c.Close()
	}
}

// hold keeps a tunnel's connection until close; false when that has been.
func (p *proxy) hold(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.tunnels[c] = true
	}
	return !p.closed
}

func (p *proxy) drop(c net.Conn) {
	_ = c.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.tunnels, c)
}

// refusedHosts are the hosts that Hosts refused, each once.
func (p *proxy) refusedHosts() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.refused...)
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tunnel := r.Method == http.MethodConnect
	if tunnel {
		calls.SetHeader(w.Header(), "Connection", "close") // of an answer that refuses
	}
	target, port := r.URL.Host, "80"
	if tunnel {
		target, port = r.Host, "443"
	} else if r.URL.Scheme != "http" || target == "" {
		http.Error(w, "OnlyBash's sandbox: this is a proxy, not a web server", http.StatusBadRequest)
		return
	}
	host := target
	if h, at, err := net.SplitHostPort(target); err == nil {
		host, port = h, at
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || host == "" {
		http.Error(w, "OnlyBash's sandbox: not a host and port: "+strconv.Quote(target), http.StatusBadRequest)
		return
	}
	if _, err := p.ask(host, uint16(n)); err != nil {
		http.Error(w, "OnlyBash's sandbox: "+err.Error(), http.StatusForbidden)
		return
	}
	if tunnel {
		p.tunnel(w, r, net.JoinHostPort(strings.Trim(host, "[]"), port))
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	for _, h := range hopHeaders(out.Header) {
		out.Header.Del(h)
	}
	out.Host = r.URL.Host // what was asked about, whatever the header says
	way := p.direct
	if own, err := http.ProxyFromEnvironment(out); err == nil && own != nil {
		way = p.via
	}
	res, err := way.RoundTrip(out)
	if err != nil {
		p.badGateway(w, err)
		return
	}
	defer func() { _ = res.Body.Close() }()
	for _, h := range hopHeaders(res.Header) {
		res.Header.Del(h)
	}
	for k, v := range res.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(res.StatusCode)
	flush := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			_ = flush.Flush()
		}
		if err != nil {
			return
		}
	}
}

// hopHeaders are the headers of one connection.
func hopHeaders(h http.Header) []string {
	out := []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}
	for _, v := range h.Values("Connection") {
		for _, name := range strings.Split(v, ",") {
			out = append(out, strings.TrimSpace(name))
		}
	}
	return out
}

func (p *proxy) badGateway(w http.ResponseWriter, err error) {
	code := http.StatusBadGateway
	if errors.Is(err, errOwnAddress) {
		code = http.StatusForbidden
	}
	http.Error(w, "OnlyBash's sandbox: "+err.Error(), code)
}

func (p *proxy) ask(host string, port uint16) (named bool, err error) {
	named, err = p.hosts(host, port)
	if err != nil {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, h := range p.refused {
			if h == host {
				return named, err
			}
		}
		if len(p.refused) < 20 {
			p.refused = append(p.refused, host)
		}
	}
	return named, err
}

func (p *proxy) tunnel(w http.ResponseWriter, r *http.Request, addr string) {
	out, err := p.connect(r.Context(), addr)
	if err != nil {
		p.badGateway(w, err)
		return
	}
	in, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		_ = out.Close()
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer p.drop(in)
	defer p.drop(out)
	if !p.hold(in) || !p.hold(out) {
		return
	}
	_ = in.SetDeadline(time.Time{})
	if _, err := io.WriteString(in, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(out, buffered.Reader)
		closeWrite(out)
	}()
	_, _ = io.Copy(in, out)
	closeWrite(in)
	<-done
}

func closeWrite(c net.Conn) {
	if h, ok := c.(interface{ CloseWrite() error }); ok {
		_ = h.CloseWrite()
		return
	}
	_ = c.Close()
}

// connect opens a connection to addr, through the proxy that this program's
// own environment names, if it does.
func (p *proxy) connect(ctx context.Context, addr string) (net.Conn, error) {
	via, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: addr}})
	if err != nil {
		return nil, err
	}
	if via == nil || via.Scheme != "http" {
		return p.dial(ctx, "tcp", addr)
	}
	at := via.Host
	if via.Port() == "" {
		at = net.JoinHostPort(via.Hostname(), "80")
	}
	c, err := (&net.Dialer{Timeout: 30 * time.Second}).DialContext(ctx, "tcp", at)
	if err != nil {
		return nil, err
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{}}
	if u := via.User; u != nil {
		pass, _ := u.Password()
		calls.SetHeader(req.Header, "Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(u.Username()+":"+pass)))
	}
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	if err = req.Write(c); err == nil {
		var res *http.Response
		// One byte at a time: what follows the answer belongs to the command.
		if res, err = http.ReadResponse(bufio.NewReaderSize(oneByte{c}, 16), req); err == nil && res.StatusCode != http.StatusOK {
			err = errs.Errorf("the proxy %s answered %s", via.Host, res.Status)
		}
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}

type oneByte struct{ r io.Reader }

func (o oneByte) Read(b []byte) (int, error) { return o.r.Read(b[:min(1, len(b))]) }

var errOwnAddress = errors.New("that name leads to an address of this computer; allow the address too, such as 127.0.0.1:3000")

// dial connects directly. A name that leads to this computer, or to an
// address that only its own network answers for, does not count for it.
func (p *proxy) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 30 * time.Second}
	d.Control = func(_, address string, _ syscall.RawConn) error {
		h, port, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		h, _, _ = strings.Cut(h, "%")
		ip := net.ParseIP(h)
		if ip == nil || !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsLinkLocalUnicast() {
			return nil
		}
		n, _ := strconv.ParseUint(port, 10, 16)
		if named, err := p.hosts(h, uint16(n)); err == nil && named {
			return nil
		}
		if asked, _, err := net.SplitHostPort(addr); err == nil && strings.EqualFold(strings.TrimSuffix(asked, "."), "localhost") {
			return nil // the name of nothing else, and it was allowed
		}
		return errOwnAddress
	}
	return d.DialContext(ctx, network, addr)
}
