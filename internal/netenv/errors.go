package netenv

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const thenRestart = ", then run: onlybash restart"

// Error is a proxy's or a certificate's failure in words for a person: what
// is wrong and which setting helps. It never holds a user name or password.
type Error struct {
	What, Do string
	passes   bool
	err      error
}

func (e *Error) Error() string { return e.What + ". " + e.Do }
func (e *Error) Unwrap() error { return e.err }

// Passes reports a failure that may be gone when the request is sent again.
func (e *Error) Passes() bool { return e.passes }

// Timeout keeps url.Error's answer right.
func (e *Error) Timeout() bool {
	var t interface{ Timeout() bool }
	return errors.As(e.err, &t) && t.Timeout()
}

func plainProxy(u *url.URL) string { return u.Scheme + "://" + u.Host }

func wantsPassword(name string, proxy *url.URL) *Error {
	if proxy.User != nil {
		return &Error{What: "The proxy " + proxy.Host + " refuses the user name or password (HTTP 407)", Do: "Correct them in " + name + thenRestart}
	}
	return &Error{What: "The proxy " + proxy.Host + " wants a user name and password (HTTP 407)", Do: "Put them in " + name + " as http://USER:PASSWORD@" + proxy.Host + thenRestart}
}

// connectAnswer explains a proxy that does not open the way to an https host.
func connectAnswer(_ context.Context, proxy *url.URL, req *http.Request, resp *http.Response) error {
	name, _ := proxyVar("https")
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusProxyAuthRequired:
		return wantsPassword(name, proxy)
	}
	return &Error{
		What:   "The proxy " + proxy.Host + " does not let " + strings.TrimSuffix(req.Host, ":443") + " through (HTTP " + resp.Status + ")",
		Do:     "Ask who runs it to allow that host. If it needs no proxy, add it to NO_PROXY" + thenRestart,
		passes: resp.StatusCode >= 500,
	}
}

// explain puts a proxy or certificate failure into words. Any other error is
// returned as it is. asked: the server wanted a client certificate and there
// is none.
func explain(u *url.URL, err error, asked bool) error {
	var done *Error
	if errors.As(err, &done) {
		return err
	}
	name, _ := proxyVar(u.Scheme)
	host, toProxy := u.Host, false
	proxy, _ := proxyFor(u)
	var op *net.OpError
	if proxy != nil && errors.As(err, &op) && op.Op == "proxyconnect" {
		host, toProxy = "the proxy "+proxy.Host, true
	}
	var cert *tls.CertificateVerificationError
	text := err.Error()
	switch {
	case errors.As(err, &cert):
		what, do := untrusted(host, cert)
		return &Error{What: what, Do: do, err: err}
	case asked && closed(err),
		strings.Contains(text, "remote error: tls: certificate required"),
		strings.Contains(text, "remote error: tls: bad certificate"),
		strings.Contains(text, "remote error: tls: unknown certificate"):
		certName, file := first(certVars...)
		if file == "" {
			return &Error{What: host + " wants a client certificate", Do: "Set " + certVars[0] + " and " + keyVars[0] + " to its PEM files" + thenRestart, err: err}
		}
		return &Error{What: host + " refuses the client certificate " + file, Do: "Check that it is the right one and has not expired (" + certName + ")", err: err}
	case toProxy:
		return &Error{What: "The proxy " + proxy.Host + " does not answer (" + root(err) + ")", Do: "Correct " + name + thenRestart, passes: true, err: err}
	}
	return err
}

// closed reports that the other side ended the connection.
func closed(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	text := err.Error() // syscall's numbers differ between systems
	for _, s := range []string{"use of closed network connection", "broken pipe", "connection reset", "forcibly closed", "connection was aborted", "server closed", "remote error: tls: handshake failure"} {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

func untrusted(host string, err *tls.CertificateVerificationError) (what, do string) {
	what = "The certificate of " + host + " is not trusted (" + root(err) + ")"
	var invalid x509.CertificateInvalidError
	var name x509.HostnameError
	switch {
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return what, "Check the clock of this machine; otherwise the server needs a new certificate."
	case errors.As(err, &name):
		return what, "Check the host in the address, and that no proxy answers in its place."
	}
	_, path := first(extraCA)
	if path == "" {
		return what, "If your company's network replaces certificates, set " + extraCA + " to its CA file (PEM)" + thenRestart
	}
	if _, _, rerr := readCA(path); rerr != nil {
		return what, extraCA + " is not used: " + rerr.Error() + ". Correct it" + thenRestart
	}
	return what, "The authority that signed it is not in " + path + " (" + extraCA + "). Add it" + thenRestart
}

func root(err error) string {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return strings.TrimPrefix(err.Error(), "x509: ")
		}
		err = next
	}
}
