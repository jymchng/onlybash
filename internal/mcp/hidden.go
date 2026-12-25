package mcp

import (
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// What `mcp get` shows of a server's entry: a ${VAR} by its name, and *** for
// what is, or may be, a credential written into the file.

const hiddenValue = "***"

var (
	secretWordRE = lazyregexp.New(`(?i)^["']?(sk-|gh[opsur]_|github_pat_|glpat-|xox[a-z]-|npm_|hf_|AKIA|eyJ)`)
	loginRE      = lazyregexp.New(`://[^/@\s]+@`)
	queryRE      = lazyregexp.New(`([?&])([^=&#\s]+)=([^&#\s]*)`)
	schemeRE     = lazyregexp.New(`(?i)^(bearer|basic|token)?\s*$`)
)

// Hidden is c for a person to look at, without its credentials.
func (c ServerConfig) Hidden() ServerConfig {
	c.URL = PlainText(c.URL)
	c.Args = slices.Clone(c.Args)
	next := false // the value of a flag such as --api-key
	for i, a := range c.Args {
		name, value, is := strings.Cut(a, "=")
		flag := strings.HasPrefix(a, "-")
		switch {
		case next && !flag:
			c.Args[i] = secretText(a)
		case is && credentialRE.MatchString(name) && !strings.ContainsAny(name, "/ "):
			c.Args[i] = name + "=" + secretText(value)
		default:
			c.Args[i] = PlainText(a)
		}
		next = flag && !is && credentialRE.MatchString(a)
	}
	c.Env, c.Headers = maps.Clone(c.Env), maps.Clone(c.Headers)
	for k, v := range c.Env {
		if c.Env[k] = PlainText(v); credentialRE.MatchString(k) {
			c.Env[k] = secretText(v)
		}
	}
	for k, v := range c.Headers {
		c.Headers[k] = secretText(v)
	}
	return c
}

// Readable is e's configuration for a screen. One that waits for an approval is
// shown whole: a hidden argument could be the command to look at.
func (e Entry) Readable() ServerConfig {
	if e.NeedsApproval {
		return e.Shown()
	}
	return e.Shown().Hidden()
}

// secretText is a credential: only references, and the word before one, stay.
func secretText(s string) string {
	refs := varRE.ReplaceAllStringFunc(s, func(m string) string {
		if name, _, ok := strings.Cut(m, ":-"); ok {
			return name + ":-" + hiddenValue + "}"
		}
		return m
	})
	if s == "" || refs != "" && varRE.MatchString(s) && schemeRE.MatchString(varRE.ReplaceAllString(s, "")) {
		return refs
	}
	return hiddenValue
}

// PlainText is any other text about a server, without a login in an address or what looks
// like a key.
func PlainText(s string) string {
	if secretWordRE.MatchString(s) {
		return hiddenValue
	}
	s = loginRE.ReplaceAllString(s, "://"+hiddenValue+"@")
	return queryRE.ReplaceAllStringFunc(s, func(m string) string {
		p := queryRE.FindStringSubmatch(m)
		if !credentialRE.MatchString(p[2]) {
			return m
		}
		return p[1] + p[2] + "=" + secretText(p[3])
	})
}
