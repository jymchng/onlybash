package model

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/netenv"
)

// Problem is a provider's refusal, or a connection that failed, in words for
// a person: what is wrong, the command that gets further, and what the
// provider said. `onlybash doctor` and a failed turn print the same text.
type Problem struct {
	_        [0]func()
	What, Do string
	// Says is the provider's own message, without the API key.
	Says  string
	who   string
	noAPI bool
	down  bool  // ErrUnavailable
	kind  error // ErrRateLimited, ErrInvalidRequest, …, or nil
	cause error // the connection's error, or nil
	// failure and details are for FailureKind.
	failure, details string
	about            errorField
}

func (p *Problem) Error() string {
	out := p.What + "."
	if p.Do != "" {
		out += " " + p.Do
	}
	if p.Says != "" {
		if !strings.HasSuffix(out, ".") {
			out += " ·" // a command: nothing may look like a part of it
		}
		out += " " + p.who + " says: " + p.Says
	}
	return out
}

func (p *Problem) Unwrap() []error {
	var out []error
	if p.down {
		out = append(out, ErrUnavailable)
	}
	for _, err := range []error{p.kind, p.cause} {
		if err != nil {
			out = append(out, err)
		}
	}
	return out
}

// StillTooLong is err, a prompt over the model's limit, with what was tried
// and what a person can do. The provider's words name the limit.
func StillTooLong(err error, what, do string) error {
	out := Problem{who: "The provider", Says: truncateForError(err.Error()), kind: ErrContextOverflow}
	if p := (*Problem)(nil); errors.As(err, &p) {
		out = *p
		out.kind = ErrContextOverflow
	}
	out.What, out.Do = what, do
	return &out
}

// NoAPI reports that the address answered, but has no such API.
func (p *Problem) NoAPI() bool { return p.noAPI }

//go:noinline
func (c ProviderConfig) displayName() string {
	if c.Name != "" {
		return c.Name
	}
	return string(c.wire())
}

// refusal is an error body's code (or type) and message.
func refusal(status int, body []byte) (code, msg string) {
	text := strings.TrimSpace(string(body))
	if list := []json.RawMessage(nil); json.Unmarshal(body, &list) == nil && len(list) == 1 {
		return refusal(status, list[0])
	}
	var e struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  any             `json:"detail"`
	}
	if json.Unmarshal(body, &e) == nil {
		var in struct {
			Type    string `json:"type"`
			Code    any    `json:"code"`
			Message string `json:"message"`
		}
		var s string
		switch {
		case json.Unmarshal(e.Error, &in) == nil && (in.Message != "" || in.Type != ""):
			if code, _ = in.Code.(string); code == "" {
				code = in.Type
			}
			return code, firstNonEmpty(in.Message, in.Type)
		case json.Unmarshal(e.Error, &s) == nil && s != "":
			return "", firstNonEmpty(e.Message, s)
		case e.Message != "":
			return "", e.Message
		}
		if s, ok := e.Detail.(string); ok && s != "" {
			return "", s
		}
		if l, _ := e.Detail.([]any); len(l) > 0 { // each a field and what is wrong with it
			if d, _ := l[0].(map[string]any); d["msg"] != nil {
				return "", fmt.Sprint(d["msg"], " (", d["loc"], ")")
			}
		}
		return "", text
	}
	if strings.HasPrefix(text, "<") {
		return "", firstNonEmpty(pageTitle(text), http.StatusText(status))
	}
	return "", text
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

var titleTag = lazyregexp.New(`(?is)<title[^>]*>(.*?)</title>`)

// pageTitle is a web page's title: a proxy's or a gateway's error page.
func pageTitle(body string) string {
	m := titleTag.FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
}

const (
	anotherModel = "Pick another with /model, or start with onlybash --model ID."
	thenRestart  = ", then run: onlybash restart"
)

// outOfCredit reports a refusal that only paying or a new period ends. A
// plain "exceeded your quota" is not one: Google says it for a minute's limit.
func outOfCredit(status int, code, msg string) bool {
	if status == http.StatusPaymentRequired || code == "insufficient_quota" || code == "billing_error" {
		return true
	}
	m := strings.ToLower(msg)
	return status < 500 && (strings.Contains(m, "credit balance") || strings.Contains(m, "insufficient credit") || strings.Contains(m, "insufficient balance"))
}

// statusProblem explains an answer that is not 200. url is the request's.
func statusProblem(cfg ProviderConfig, model, url string, status int, body []byte) error {
	code, msg := refusal(status, body)
	who := cfg.displayName()
	p := &Problem{who: who, about: fieldOfBody(body)}
	p.failure, p.details = httpFailure(status, code, msg)
	if cfg.APIKey != "" {
		msg = strings.ReplaceAll(msg, cfg.APIKey, "[API key]")
	}
	p.Says = truncateForError(msg)
	lower := strings.ToLower(msg)
	h := fmt.Sprintf(" (HTTP %d)", status)
	switch {
	case status == http.StatusTooManyRequests && !overRate.MatchString(msg):
		p.kind = ErrRateLimited
	case status == http.StatusTooManyRequests:
		p.kind = ErrContextOverflow
		p.What = "The conversation has more tokens than " + who + " takes from you in a minute" + h
		return p
	case status == http.StatusRequestEntityTooLarge, status == http.StatusBadRequest && isContextOverflow(string(body)):
		p.kind = ErrContextOverflow
		p.What = "The conversation is too long for the model" + h
		return p
	case status >= 400 && status < 500:
		p.kind = ErrInvalidRequest
	}
	switch {
	case outOfCredit(status, code, msg):
		if code == "insufficient_quota" {
			h = fmt.Sprintf(" (HTTP %d %s)", status, code)
		}
		p.What = who + " has no credit left for this key" + h
		p.Do = "Add credit in your account there, or pick another provider with /model."
	case status == http.StatusUnauthorized, status == http.StatusBadRequest && (strings.Contains(lower, "incorrect api key") || strings.Contains(lower, "api key not valid")):
		p.What, p.Do = keyRefused(cfg, who, h)
	case status < 500 && refusesTools(lower) != "":
		p.What = who + " " + refusesTools(lower) + ", and OnlyBash needs them" + h
		p.Do = anotherModel
		if strings.Contains(lower, "tool-call-parser") {
			p.Do = "Start the server with --enable-auto-tool-choice and --tool-call-parser NAME; its documentation has the name for your model."
		}
	case status == http.StatusForbidden:
		p.What = who + " does not allow this with your key" + h
		p.Do = "Check what the key may use. " + anotherModel
	case status == http.StatusTooManyRequests:
		p.What = who + " accepts no more requests for now" + h
		p.Do = "Wait a little and send it again, or pick another model with /model."
	case code == "model_not_found", strings.Contains(lower, "not a valid model"),
		status == http.StatusNotFound && strings.Contains(lower, "model"):
		p.down = true
		p.What = fmt.Sprintf("%s does not have the model %q%s", who, model, h)
		p.Do = anotherModel
	case status == http.StatusNotFound, status == http.StatusMethodNotAllowed:
		p.noAPI = true
		p.What = "There is no " + string(cfg.wire()) + " API at " + plainURL(url) + h
		p.Do = checkBaseURL(who)
	case status >= 500:
		p.down = true
		p.What = who + " has a problem of its own" + h
		p.Do = "Send it again later, or pick another model with /model."
	default:
		p.What = who + " refused the request" + h
	}
	return p
}

func keyRefused(cfg ProviderConfig, who, h string) (what, do string) {
	if cfg.APIKey == "" {
		// The daemon has the variables it started with, not the shell's.
		return who + " got no API key" + h, "Store one: onlybash auth login " + who + " · or, if a variable holds it, run from that shell: onlybash restart"
	}
	what = who + " refused the API key" + h
	src := cfg.KeySource
	switch {
	case strings.HasPrefix(src, "$"), src == "ONLYBASH_API_KEY":
		return what, "Correct the variable " + strings.TrimPrefix(src, "$") + thenRestart
	case strings.HasPrefix(src, "settings "):
		return what, "Correct " + strings.TrimPrefix(src, "settings ") + " in the settings file."
	case src == "apiKeyHelper":
		return what, "Check the command in apiKeyHelper" + thenRestart
	}
	return what, "Store the right one: onlybash auth login " + who
}

func checkBaseURL(who string) string {
	return "Correct the address with: onlybash config set providers." + who + ".baseUrl URL"
}

// plainURL is a URL without what may be secret in it.
func plainURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return "the base URL"
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

// notAPIProblem explains a 200 answer that is not the API's JSON, such as a
// sign-in page.
func notAPIProblem(cfg ProviderConfig, url string, body []byte, err error) error {
	who := cfg.displayName()
	p := &Problem{who: who, cause: err, What: plainURL(url) + " answers, but not as an " + string(cfg.wire()) + " API", Do: checkBaseURL(who)}
	if text := strings.TrimSpace(string(body)); strings.HasPrefix(text, "<") {
		p.Says = pageTitle(text)
		p.Do = "If that is your network's sign-in page, open it in a browser. " + p.Do
	}
	return p
}

// ExplainConnection is err, from a request to cfg's address, in words.
func ExplainConnection(cfg ProviderConfig, err error) error { return connectionProblem(cfg, err) }

// connectionProblem explains a request that got no answer. Another error (a
// request that could not be built, a sign-in that expired) is returned as it is.
func connectionProblem(cfg ProviderConfig, err error) error {
	if silent := (*silentError)(nil); errors.As(err, &silent) {
		return silent.problem()
	}
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	who := cfg.displayName()
	var known *netenv.Error
	if errors.As(err, &known) { // a proxy or a certificate
		return &Problem{who: who, cause: err, What: known.What, Do: known.Do}
	}
	u, perr := url.Parse(ue.URL)
	if perr != nil {
		return err
	}
	host, local := u.Host, isLoopback(u.Hostname())
	root := rootCause(ue.Err)
	p := &Problem{who: who, cause: err}
	var dns *net.DNSError
	switch {
	case strings.Contains(root, "server gave HTTP response to HTTPS client"):
		p.What = host + " speaks http, not https"
		p.Do = checkBaseURL(who)
	case errors.As(err, &dns):
		p.What = "The address of " + u.Hostname() + " cannot be found (" + lastPart(dns.Err) + ")"
		p.Do = "Check the network. If the name is wrong: onlybash config set providers." + who + ".baseUrl URL"
	case ue.Timeout():
		p.What = host + " took too long to answer"
		p.Do = "Check the network, and HTTPS_PROXY if you need a proxy, then send it again."
	case local:
		p.What = "Nothing answers at " + host + " (" + root + ")"
		p.Do = "Start the server of " + who + ", or pick another provider with /model or onlybash --provider NAME."
	default:
		p.What = "No connection to " + host + " (" + root + ")"
		p.Do = "Check the network and the firewall, and HTTPS_PROXY if you need a proxy, then send it again."
	}
	return p
}

// staysBroken reports a failure that sending again cannot end.
func staysBroken(err error) bool {
	var known *netenv.Error
	var cert *tls.CertificateVerificationError
	return errors.As(err, &known) && !known.Passes() || errors.As(err, &cert)
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// lastPart is "network is unreachable" of "dial udp …: connect: network is
// unreachable".
func lastPart(s string) string { return s[strings.LastIndex(": "+s, ": "):] }

func rootCause(err error) string {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return strings.TrimPrefix(err.Error(), "x509: ")
		}
		err = next
	}
}

// refusedError is a refusal in other words than a Problem's, for FailureKind.
type refusedError struct {
	error
	failure, details string
}

func (e *refusedError) Unwrap() error { return e.error }

// httpFailure is FailureKind for an answer that is not 200.
func httpFailure(status int, code, msg string) (kind, details string) {
	details = strings.TrimSpace(fmt.Sprint(status, " ", http.StatusText(status)))
	lower := strings.ToLower(msg)
	switch {
	case outOfCredit(status, code, msg):
		return "billing_error", details
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return "authentication_failed", details
	case status == http.StatusTooManyRequests:
		return "rate_limit", details
	case code == "model_not_found", strings.Contains(lower, "not a valid model"), status == http.StatusNotFound && strings.Contains(lower, "model"):
		return "model_not_found", details
	case status >= 500:
		return "server_error", details
	}
	return "invalid_request", details
}

// ConnectionFailed is Failure for a provider that cannot be reached.
const ConnectionFailed = "connection_failed"

// Failure is why a provider gave no answer: a word of FailureKind or
// ConnectionFailed, "" for an error of another kind.
func Failure(err error) string {
	kind, _ := FailureKind(err)
	if kind != "unknown" {
		return kind
	}
	ue, p := (*url.Error)(nil), (*Problem)(nil)
	if (errors.As(err, &ue) || errors.As(err, &p) && p.cause != nil) && !staysBroken(err) {
		return ConnectionFailed // or a network's sign-in page answered
	}
	return ""
}

// Passes reports whether a Failure usually ends by itself, so that the same
// request is worth sending again later.
func Passes(failure string) bool {
	return failure == "server_error" || failure == "rate_limit" || failure == ConnectionFailed
}

// FailureKind sorts an error of a model request into the types that a
// StopFailure hook of Claude Code knows, "unknown" for one that fits none,
// such as a connection that failed. details is the HTTP status, if any.
func FailureKind(err error) (kind, details string) {
	var p *Problem
	var r *refusedError
	switch {
	case errors.As(err, &p) && p.failure != "":
		return p.failure, p.details
	case errors.As(err, &r):
		return r.failure, r.details
	case errors.Is(err, auth.ErrSignInAgain):
		return "authentication_failed", ""
	case errors.Is(err, ErrTransient), errors.Is(err, ErrUnavailable): // before the limit: an overloaded service is both
		return "server_error", ""
	case errors.Is(err, ErrRateLimited):
		return "rate_limit", ""
	case errors.Is(err, ErrInvalidRequest), errors.Is(err, ErrContextOverflow):
		return "invalid_request", ""
	}
	return "unknown", ""
}
