// Package aws signs requests to Amazon Web Services and finds the credentials
// for it the way AWS's own tools do. It has no dependency: the rules are
// public (Signature Version 4, the credential provider chain) and what
// OnlyBash needs of them is small.
package aws

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
)

// Credentials are what a request is signed with. No way of printing them
// shows more than where they are from.
type Credentials struct {
	AccessKeyID, SecretAccessKey, SessionToken string
	Expires                                    time.Time // zero: they do not say
	Source                                     string    // for a person: "profile dev"
}

// Format is every fmt verb.
func (c Credentials) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte("AWS credentials of " + c.Source))
}

// LogValue is what a log gets.
func (c Credentials) LogValue() slog.Value { return slog.StringValue("AWS credentials of " + c.Source) }

// MarshalJSON keeps them out of files.
func (c Credentials) MarshalJSON() ([]byte, error) { return []byte(`"[AWS credentials]"`), nil }

// Hide takes the credentials out of text. AWS answers a wrong signature with
// the whole text to sign, the session token included.
func (c Credentials) Hide(text string) string {
	for _, s := range []string{c.SecretAccessKey, c.SessionToken, c.AccessKeyID} {
		if s != "" {
			text = strings.ReplaceAll(text, s, "[AWS credentials]")
			text = strings.ReplaceAll(text, encode(s), "[AWS credentials]")
		}
	}
	return text
}

const (
	algorithm = "AWS4-HMAC-SHA256"
	longTime  = "20060102T150405Z"
)

// unsigned are headers that a proxy or net/http may change on the way.
var unsigned = []string{"authorization", "user-agent", "accept-encoding", "connection", "expect", "x-amzn-trace-id"}

// Sign adds the Signature Version 4 headers for body to r. Every header that
// r is to have must be there already.
func Sign(r *http.Request, body []byte, c Credentials, region, service string, now time.Time) {
	calls.SetHeader(r.Header, "X-Amz-Date", now.UTC().Format(longTime))
	r.Header.Del("X-Amz-Security-Token")
	if c.SessionToken != "" {
		calls.SetHeader(r.Header, "X-Amz-Security-Token", c.SessionToken)
	}
	r.Header.Del("Authorization")
	s := signing(r, body, region, service, now)
	calls.SetHeader(r.Header, "Authorization", algorithm+" Credential="+c.AccessKeyID+"/"+s.scope+
		", SignedHeaders="+s.names+", Signature="+s.signature(c.SecretAccessKey))
}

// toSign is one request on its way to a signature.
type toSign struct{ canonical, names, scope, text, region, service, day string }

func signing(r *http.Request, body []byte, region, service string, now time.Time) toSign {
	now = now.UTC()
	host := r.Host
	if host == "" {
		host = r.URL.Host
	}
	headers := map[string]string{"host": host}
	for name, values := range r.Header {
		name = strings.ToLower(name)
		if slices.Contains(unsigned, name) {
			continue
		}
		var all []string
		for _, v := range values {
			all = append(all, strings.Join(strings.Fields(v), " "))
		}
		headers[name] = strings.Join(all, ",")
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	slices.Sort(names)
	s := toSign{names: strings.Join(names, ";"), region: region, service: service, day: now.Format("20060102")}
	var b strings.Builder
	b.WriteString(r.Method + "\n" + canonicalPath(r.URL.EscapedPath()) + "\n" + canonicalQuery(r.URL.RawQuery) + "\n")
	for _, name := range names {
		b.WriteString(name + ":" + headers[name] + "\n")
	}
	b.WriteString("\n" + s.names + "\n" + digest(body))
	s.canonical = b.String()
	s.scope = s.day + "/" + region + "/" + service + "/aws4_request"
	s.text = algorithm + "\n" + now.Format(longTime) + "\n" + s.scope + "\n" + digest([]byte(s.canonical))
	return s
}

func (s toSign) signature(secret string) string {
	key := []byte("AWS4" + secret)
	for _, part := range []string{s.day, s.region, s.service, "aws4_request"} {
		key = mac(key, part)
	}
	return hex.EncodeToString(mac(key, s.text))
}

func mac(key []byte, text string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(text))
	return h.Sum(nil)
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// canonicalPath is the path as it is sent, without "." and ".." and encoded
// once more, as every service but S3 wants it.
func canonicalPath(sent string) string {
	var out []string
	for _, part := range strings.Split(sent, "/") {
		switch part {
		case "", ".":
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, encode(part))
		}
	}
	path := "/" + strings.Join(out, "/")
	if strings.HasSuffix(sent, "/") && len(out) > 0 {
		path += "/"
	}
	return path
}

func canonicalQuery(raw string) string {
	if raw == "" {
		return ""
	}
	type pair struct{ key, value string }
	var pairs []pair
	for _, kv := range strings.Split(raw, "&") {
		k, v, _ := strings.Cut(kv, "=")
		pairs = append(pairs, pair{again(k), again(v)})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].key != pairs[j].key {
			return pairs[i].key < pairs[j].key
		}
		return pairs[i].value < pairs[j].value
	})
	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = p.key + "=" + p.value
	}
	return strings.Join(out, "&")
}

// again is a query's word decoded and encoded the way AWS does it.
func again(s string) string {
	if d, err := url.QueryUnescape(s); err == nil {
		s = d
	}
	return encode(s)
}

// Escape is one segment of a path, encoded for the wire: a model's ARN has
// "/" and ":" in it.
func Escape(s string) string { return encode(s) }

func encode(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-_.~", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&15])
	}
	return b.String()
}
