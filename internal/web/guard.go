package web

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
)

// KeyHeader carries the key that a browser got when it signed in. Another
// site cannot send it, and a cookie alone, which browsers send to every port
// of a name, opens nothing.
const KeyHeader = "X-OnlyBash-Web"

const maxBody = 256 << 10

// Reach says how browsers get to the server, and so which names it answers to.
type Reach struct {
	Addr  string            // host:port it listens on
	Cert  *x509.Certificate // of its own TLS, or nil
	Proxy string            // https://name of the proxy in front, or ""
}

// Check refuses what would send conversations over a network in the clear.
func (r *Reach) Check() error {
	host, _, err := net.SplitHostPort(r.Addr)
	if err != nil {
		return errs.Errorf("--addr must be HOST:PORT, such as 127.0.0.1:8081: %w", err)
	}
	if r.Proxy != "" {
		u, err := url.Parse(r.Proxy)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("--behind-proxy must be the address that people open, such as https://onlybash.example.com")
		}
		if r.Cert != nil {
			return errors.New("give --cert and --key, or --behind-proxy, not both")
		}
		r.Proxy = strings.TrimSuffix(strings.ToLower(u.Host), ":443")
		return nil
	}
	if r.Cert == nil && !loopback(host) {
		return errs.Errorf("%s can be reached from other computers, and then everybody on the way could read your conversations and use your session. Give a certificate (--cert FILE --key FILE), or, when a proxy in front does the TLS, --behind-proxy https://NAME. To reach this computer from yours without either: ssh -L 8081:127.0.0.1:8081 HOST", r.Addr)
	}
	return nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

func (r *Reach) secure() bool { return r.Cert != nil || r.Proxy != "" }

// answers reports whether a request may name host. A name of another site that
// leads here (DNS rebinding) is none of them.
func (r *Reach) answers(host string) bool {
	if r.Proxy != "" {
		return strings.EqualFold(host, r.Proxy) || strings.EqualFold(host, r.Proxy+":443")
	}
	u, err := url.Parse("//" + host)
	if err != nil || u.Host != host || u.User != nil {
		return false
	}
	name := strings.ToLower(u.Hostname())
	if r.Cert != nil {
		return name != "" && r.Cert.VerifyHostname(name) == nil
	}
	own, _, _ := net.SplitHostPort(r.Addr)
	return name == "localhost" || name == "127.0.0.1" || name == "::1" || name == strings.ToLower(own)
}

// origin is what a browser says for host: without the port that is usual.
func (r *Reach) origin(host string) string {
	if r.secure() {
		return "https://" + strings.TrimSuffix(host, ":443")
	}
	return "http://" + strings.TrimSuffix(host, ":80")
}

// problem is a refusal, with a sentence for the person.
type problem struct {
	status  int
	code    string
	message string
	retry   int // seconds
}

func (p *problem) Error() string { return p.message }

func refuse(status int, code, message string) *problem {
	return &problem{status: status, code: code, message: message}
}

func notAllowed() *problem {
	return refuse(http.StatusForbidden, "not_allowed", "The browser cannot do this. Use the terminal.")
}

// guard is what every request has to pass before anything else looks at it.
func (r *Reach) guard(req *http.Request) *problem {
	if !r.answers(req.Host) {
		return refuse(http.StatusMisdirectedRequest, "wrong_host", "This server does not answer to that name. Open the address that onlybash web printed.")
	}
	own := r.origin(req.Host)
	from := req.Header.Values("Origin")
	for _, o := range from {
		if !strings.EqualFold(o, own) {
			return refuse(http.StatusForbidden, "wrong_origin", "Another site sent this request.")
		}
	}
	api := isAPI(req.URL.Path)
	if site := req.Header.Get("Sec-Fetch-Site"); api && site != "" && site != "same-origin" {
		return refuse(http.StatusForbidden, "wrong_origin", "Another site sent this request.")
	}
	if req.Method == http.MethodGet || req.Method == http.MethodHead && !api {
		return nil
	}
	if req.Method != http.MethodPost || !api {
		return notAllowed()
	}
	if len(from) != 1 {
		return refuse(http.StatusForbidden, "wrong_origin", "The request does not say which page sent it.")
	}
	want := "application/json"
	if req.URL.Path == picturesPath { // no type that another site can send unasked, either
		want = pictureType
	}
	if ct, _, err := mime.ParseMediaType(req.Header.Get("Content-Type")); err != nil || ct != want {
		return refuse(http.StatusUnsupportedMediaType, "invalid_request", "The body must be "+want+".")
	}
	return nil
}

func isAPI(path string) bool {
	return path == "/v1" || path == "/web" || strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/web/")
}

// decode reads a body with no field but those of v.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, more := dec.Token(); !errors.Is(more, io.EOF) {
			err = errors.New("there is more after the object")
		}
	}
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return refuse(http.StatusRequestEntityTooLarge, "too_large", "This is more than one request may have.")
	}
	if err != nil {
		return refuse(http.StatusBadRequest, "invalid_request", "The request is not valid: "+err.Error())
	}
	return nil
}

func answer(w http.ResponseWriter, status int, v any) {
	calls.SetHeader(w.Header(), "Content-Type", "application/json; charset=utf-8")
	calls.SetHeader(w.Header(), "Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func fail(w http.ResponseWriter, err error) {
	var p *problem
	var a *client.APIError
	switch {
	case errors.As(err, &p):
	case errors.As(err, &a):
		p = refuse(a.Status, a.Code, a.Message)
		if a.Status == http.StatusUnauthorized { // the daemon's, about the control key
			p = refuse(http.StatusBadGateway, "daemon", "The OnlyBash daemon refused this server. Start onlybash web again.")
		}
	default:
		// The words may name the daemon's address: they are for the log.
		p = refuse(http.StatusBadGateway, "daemon", "The OnlyBash daemon did not answer. Try again; onlybash doctor says more.")
	}
	if p.retry > 0 {
		calls.SetHeader(w.Header(), "Retry-After", strconv.Itoa(p.retry))
	}
	answer(w, p.status, map[string]any{"error": map[string]any{"code": p.code, "message": p.message}})
}
