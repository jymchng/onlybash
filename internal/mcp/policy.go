package mcp

import (
	"encoding/json"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// Which servers may start (Claude Code's allowedMcpServers and
// deniedMcpServers).

// Rule names servers by exactly one of the three.
type Rule struct {
	Name    string   `json:"serverName,omitempty"`
	Command []string `json:"serverCommand,omitempty"` // with the arguments
	URL     string   `json:"serverUrl,omitempty"`     // * stands for any text
	// From is the settings file it is in.
	From string `json:"-"`
	// bad is what an entry says that names no server in one of these ways.
	bad json.RawMessage
}

type plainRule Rule

// UnmarshalJSON implements json.Unmarshaler. One wrong entry does not take
// the others away: it matches nothing, and Problem says so.
func (r *Rule) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	var p plainRule
	if json.Unmarshal(b, &raw) != nil || json.Unmarshal(b, &p) != nil || len(raw) != 1 || (p.Name == "") == (len(p.Command) == 0 && p.URL == "") {
		*r = Rule{bad: slices.Clone(b)}
		return nil
	}
	*r = Rule(p)
	return nil
}

// MarshalJSON implements json.Marshaler.
func (r Rule) MarshalJSON() ([]byte, error) {
	if r.bad != nil {
		return r.bad, nil
	}
	return json.Marshal(plainRule(r))
}

// Bad reports an entry that matches nothing because of how it is written.
func (r *Rule) Bad() bool { return r.bad != nil }

// Policy is what the settings say. The zero value lets every server start.
type Policy struct {
	Deny  []Rule
	Allow []Rule
	// Listed is where a list of allowed servers comes from; "" for no list.
	Listed string
	// Lookup is where ${NAME} in a rule's command comes from.
	Lookup func(string) (string, bool)
}

// Blocks says why the server must not start, "" when it may.
func (p *Policy) Blocks(e *Entry, lookup func(string) (string, bool)) string {
	if len(p.Deny) == 0 && p.Listed == "" {
		return ""
	}
	cfg, _ := e.Config.Expanded(lookup)
	for i := range p.Deny {
		if r := &p.Deny[i]; p.names(r, e, &cfg, false) || r.URL == "" && p.names(r, e, &e.Config, false) {
			return "blocked by deniedMcpServers in " + r.From
		}
	}
	if p.Listed == "" || e.Managed {
		return ""
	}
	remote := cfg.Transport() != TypeStdio
	named := func(r *Rule) bool { return !remote && len(r.Command) > 0 || remote && r.URL != "" }
	byName := !slices.ContainsFunc(p.Allow, func(r Rule) bool { return named(&r) })
	for i := range p.Allow {
		if r := &p.Allow[i]; (byName || r.Name == "") && p.names(r, e, &cfg, true) {
			return ""
		}
	}
	return "not in allowedMcpServers in " + p.Listed
}

// names reports whether the rule is about the server. A rule that allows has
// to fit in every reading of an address, one that denies in any.
func (p *Policy) names(r *Rule, e *Entry, cfg *ServerConfig, allows bool) bool {
	remote := cfg.Transport() != TypeStdio
	switch {
	case r.Name != "":
		return r.Name == e.Name
	case len(r.Command) > 0 && !remote:
		want, err := ServerConfig{Command: r.Command[0], Args: r.Command[1:]}.Expanded(p.Lookup)
		return err == nil && want.Command == cfg.Command && slices.Equal(want.Args, cfg.Args) || !allows && r.Command[0] == cfg.Command && slices.Equal(r.Command[1:], cfg.Args)
	case r.URL != "" && remote:
		return matchURL(r.URL, cfg.URL, allows)
	}
	return false
}

// matchURL is Claude Code's matching of an address with a pattern: a host
// written out counts for its scheme's usual port only, one with a * for every
// port, and a pattern without a path for every path.
func matchURL(pattern, address string, every bool) bool {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return false
	}
	scheme, rest, ok := strings.Cut(pattern, "://")
	if !ok || !glob(strings.ToLower(scheme), strings.ToLower(u.Scheme)) {
		return false
	}
	at := strings.IndexAny(rest, "/?")
	want := ""
	if at >= 0 {
		rest, want = rest[:at], rest[at:]
	}
	host, port := rest, ""
	if i := strings.LastIndexByte(rest, ':'); i > strings.LastIndexByte(rest, ']') {
		host, port = rest[:i], rest[i+1:]
	}
	usual := map[string]string{"https": "443", "http": "80", "wss": "443", "ws": "80"}[strings.ToLower(u.Scheme)]
	has := u.Port()
	if has == "" {
		has = usual
	}
	if port == "" {
		if port = usual; strings.Contains(host, "*") {
			port = "*"
		}
	}
	clean := func(h string) string { return strings.TrimSuffix(strings.ToLower(strings.Trim(h, "[]")), ".") }
	if !glob(clean(host), clean(u.Hostname())) || !glob(port, has) {
		return false
	}
	if want == "" {
		return true
	}
	// As written, and as a server reads it.
	written, read := u.EscapedPath(), path.Clean("/"+u.Path)
	if written == "" {
		written = "/"
	}
	if strings.HasSuffix(u.Path, "/") && read != "/" {
		read += "/"
	}
	if u.RawQuery != "" {
		written, read = written+"?"+u.RawQuery, read+"?"+u.RawQuery
	}
	a, b := glob(want, written), glob(want, read)
	return a && b || !every && (a || b)
}

// glob matches s with a pattern in which * stands for any text.
func glob(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return strings.HasSuffix(s, parts[len(parts)-1])
}

// Block marks the servers that must not start.
func (p *Policy) Block(entries []Entry, lookup func(string) (string, bool)) {
	for i := range entries {
		entries[i].Blocked = p.Blocks(&entries[i], lookup)
	}
}

// ErrBlocked is the refusal to add or connect a blocked server.
func ErrBlocked(name, why string) error {
	return errs.Errorf("MCP server %q is %s", name, why)
}
