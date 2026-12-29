package mcp

import (
	"context"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
)

// given are the credentials that a server got. What it says of a failure can
// repeat them, and goes on a screen and into lists: they are taken out.
type given struct {
	mu     sync.Mutex
	values []string
}

// newGiven finds the credentials in cfg, whose variables are expanded.
func newGiven(cfg ServerConfig) *given {
	g := &given{}
	for _, v := range cfg.Headers {
		g.add(v)
	}
	for k, v := range cfg.Env {
		if credentialRE.MatchString(k) {
			g.add(v)
		}
	}
	if cfg.Transport() == TypeStdio || cfg.HeadersHelper != "" { // these have OnlyBash's environment too
		for _, kv := range os.Environ() {
			if k, v, _ := strings.Cut(kv, "="); credentialRE.MatchString(k) {
				g.add(v)
			}
		}
	}
	hidden := cfg.Hidden().Args
	for i, a := range cfg.Args {
		if a == hidden[i] {
			continue
		}
		if name, value, ok := strings.Cut(a, "="); ok && strings.HasPrefix(hidden[i], name+"=") {
			a = value
		}
		g.add(a)
	}
	if u, err := url.Parse(cfg.URL); err == nil {
		if password, ok := u.User.Password(); ok {
			g.add(password)
		} else {
			g.add(u.User.Username())
		}
	}
	for _, p := range queryRE.FindAllStringSubmatch(cfg.URL, -1) {
		if credentialRE.MatchString(p[2]) {
			g.add(p[3])
		}
	}
	return g
}

// add notes a credential, as it is written in an address too. A short value
// may be a word, which stays.
func (g *given) add(value string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	plain, err := url.QueryUnescape(value)
	if err != nil {
		plain = value
	}
	_, bare, _ := strings.Cut(value, " ") // "Bearer …"
	for _, v := range []string{value, plain, url.QueryEscape(value), bare} {
		if len(v) >= 6 && !slices.Contains(g.values, v) {
			g.values = append(g.values, v)
		}
	}
	// The longest first: one can be a part of another.
	slices.SortStableFunc(g.values, func(a, b string) int { return len(b) - len(a) })
}

// watch notes each token that comes from source, too.
func (g *given) watch(source TokenSource) TokenSource {
	if source == nil {
		return nil
	}
	return func(ctx context.Context) (string, error) {
		token, err := source(ctx)
		if token != "" {
			g.add(token)
		}
		return token, err
	}
}

// from is err without the credentials in its text.
func (g *given) from(err error) error {
	if g == nil || err == nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	was := err.Error()
	text := was
	for _, v := range g.values {
		text = strings.ReplaceAll(text, v, hiddenValue)
	}
	if text == was {
		return err
	}
	return shownError{err, text}
}
