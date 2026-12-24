package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// typeHTTP is a hook that sends its input to a URL and reads the answer.
const typeHTTP = "http"

// hookClient follows no redirect: a person approved this URL and no other,
// and the request carries what the tool was about to do.
var hookClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

var headerVar = lazyregexp.New(`\$(\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)`)

// checkURL says what is wrong with an http hook's address.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https":
		return errors.New("url must be an http:// or https:// address")
	case u.User != nil:
		return errors.New("url must not hold a user name or password; use headers")
	}
	return nil
}

// post sends the hook's input and gives the answer the form of a command's.
func (r *Runner) post(ctx context.Context, j job, body string) (*sandbox.ExecResult, error) {
	ctx, cancel := context.WithTimeout(ctx, j.limit)
	defer cancel()
	var secrets []string // the variables' values, and what is said instead
	late := func(err error) (*sandbox.ExecResult, error) {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &sandbox.ExecResult{TimedOut: true}, nil
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the address is said already
		}
		return nil, errors.New(strings.NewReplacer(secrets...).Replace(err.Error()))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, j.h.URL, strings.NewReader(body))
	if err != nil {
		return late(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "onlybash")
	for name, v := range j.h.headers {
		req.Header.Set(name, headerVar.ReplaceAllStringFunc(v, func(ref string) string {
			if ref = strings.Trim(ref, "${}"); slices.Contains(j.h.EnvVars, ref) {
				v := os.Getenv(ref)
				if len(v) > 5 { // less is no secret, and could be any word of the answer
					inJSON, _ := json.Marshal(v)
					secrets = append(secrets, v, "[$"+ref+"]", strings.Trim(string(inJSON), `"`), "[$"+ref+"]")
				}
				return v
			}
			return ""
		}))
	}
	res, err := hookClient.Do(req)
	if err != nil {
		return late(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxOutput+1))
	if err != nil {
		return late(err)
	}
	text := strings.TrimSpace(string(data))
	switch {
	case res.StatusCode/100 == 3:
		return nil, errs.Errorf("the server answered %d, and redirects are not followed", res.StatusCode)
	case res.StatusCode/100 != 2:
		return nil, errs.Errorf("the server answered %d %s", res.StatusCode, http.StatusText(res.StatusCode))
	case len(data) > maxOutput:
		return nil, errors.New("the answer is too long")
	case text != "" && text[0] != '{':
		return nil, errors.New("the answer is not a JSON object")
	}
	// A server that repeats a header does not bring it into the events.
	return &sandbox.ExecResult{Stdout: strings.NewReplacer(secrets...).Replace(text)}, nil
}

// httpLimit is allowedHttpHookUrls or httpHookAllowedEnvVars, merged from the
// settings files. set tells an empty list, which allows nothing, from none.
type httpLimit struct {
	list []string
	set  bool
}

func (l *httpLimit) add(set *Set, path, key string, raw json.RawMessage) {
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		set.Problems = append(set.Problems, path+": "+key+" must be a list of text; taken as empty, so it allows nothing")
	}
	l.list, l.set = append(l.list, list...), true
}

// httpLimits are both lists for one group of settings files.
type httpLimits struct{ urls, vars httpLimit }

func (l *httpLimits) add(set *Set, path string, s config.HookSettings, err error) {
	if err != nil { // what it allows is not known
		l.urls.set, l.vars.set = true, true
		return
	}
	l.urls.add(set, path, "allowedHttpHookUrls", s.AllowedHTTPHookURLs)
	l.vars.add(set, path, "httpHookAllowedEnvVars", s.HTTPHookAllowedEnvVars)
}

// or is l where it is set, else other: a project's file can limit where the
// person has not, and never add to what they allow.
func (l httpLimits) or(other httpLimits) httpLimits {
	if !l.urls.set {
		l.urls = other.urls
	}
	if !l.vars.set {
		l.vars = other.vars
	}
	return l
}

// limit applies the lists to the http hooks of src.
func (l httpLimits) limit(src *Source) {
	for i := range src.Handlers {
		h := &src.Handlers[i]
		if h.Type != typeHTTP {
			continue
		}
		if l.vars.set {
			h.EnvVars = slices.DeleteFunc(h.EnvVars, func(v string) bool { return !slices.Contains(l.vars.list, v) })
		}
		if h.State == "" && l.urls.set && !slices.ContainsFunc(l.urls.list, func(p string) bool { return urlMatches(p, h.URL) }) {
			h.State, h.Problem = StateInvalid, "allowedHttpHookUrls does not have "+h.URL
		}
	}
}

// urlMatches compares an address with a pattern, in which * stands for any
// text. The host is compared by itself, so that a * there never reaches into
// the path. Without a port the pattern means the usual one.
func urlMatches(pattern, raw string) bool {
	if pattern == "*" {
		return true
	}
	u, err := url.Parse(raw)
	scheme, rest, ok := strings.Cut(pattern, "://")
	if err != nil || !ok || !wildcard(strings.ToLower(scheme), u.Scheme) {
		return false
	}
	host, path, hasPath := strings.Cut(rest, "/")
	all := !hasPath && strings.HasSuffix(host, "*") // http://localhost:*
	usual := ":80"
	if u.Scheme == "https" {
		usual = ":443"
	}
	withPort := func(host string) string {
		host = strings.ToLower(host)
		if i := strings.LastIndexByte(host, ':'); i > strings.LastIndexByte(host, ']') {
			return strings.TrimSuffix(host[:i], ".") + host[i:]
		}
		return strings.TrimSuffix(host, ".") + usual
	}
	if all && !strings.Contains(host, ":") {
		host += ":*"
	}
	if !wildcard(withPort(host), withPort(u.Host)) {
		return false
	}
	at := strings.TrimPrefix(u.EscapedPath(), "/")
	if low := strings.ToLower(at); !all && (strings.Contains(low, "..") || strings.Contains(low, "%2e")) {
		return false // it may lead out of the pattern's folder
	}
	if u.RawQuery != "" {
		at += "?" + u.RawQuery
	}
	return all || wildcard(path, at)
}

func wildcard(pattern, s string) bool {
	first, rest, star := strings.Cut(pattern, "*")
	if !star {
		return pattern == s
	}
	if !strings.HasPrefix(s, first) {
		return false
	}
	parts := strings.Split(rest, "*")
	last := parts[len(parts)-1]
	s = s[len(first):]
	for _, p := range parts[:len(parts)-1] {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return strings.HasSuffix(s, last)
}
