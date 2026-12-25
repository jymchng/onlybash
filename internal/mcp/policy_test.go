package mcp

import (
	"encoding/json"
	"testing"
)

func rules(t *testing.T, s string) []Rule {
	t.Helper()
	var out []Rule
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The table and the examples of Claude Code's page managed-mcp.
func TestServerAddressPatterns(t *testing.T) {
	for _, c := range []struct {
		pattern, address string
		want             bool
	}{
		{"https://mcp.example.com/*", "https://mcp.example.com/api", true},
		{"https://Mcp.Example.com/*", "https://mcp.example.com./api", true},
		{"https://mcp.example.com/*", "https://mcp.example.com:443/api", true},
		{"https://mcp.example.com/*", "https://mcp.example.com:8443/api", false},
		{"https://mcp.example.com/*", "http://mcp.example.com/api", false},
		{"https://mcp.example.com", "https://mcp.example.com/any/path?x=1", true},
		{"https://mcp.example.com:8443/*", "https://mcp.example.com:8443/x", true},
		{"https://mcp.example.com:8443/*", "https://mcp.example.com/x", false},
		{"https://mcp.example.com:*/*", "https://mcp.example.com/x", true},
		{"https://*.example.com/*", "https://a.example.com:9000/x", true},
		{"https://*.example.com/*", "https://example.com/x", false},
		{"https://*.example.com/*", "https://evil.org/.example.com/x", false},
		{"http://localhost:*/*", "http://localhost:3000/mcp", true},
		{"*://mcp.example.com/*", "http://mcp.example.com/x", true},
		{"*://mcp.example.com/*", "http://mcp.example.com:443/x", false},
		{"https://mcp.example.com/Api", "https://mcp.example.com/api", false},
		{"https://mcp.example.com/*", "https://mcp.example.com@evil.org/x", false},
		{"https://mcp.example.com/*", "https://mcp.example.com", true},
		{"mcp.example.com", "https://mcp.example.com/x", false},
	} {
		if got := matchURL(c.pattern, c.address, true); got != c.want {
			t.Errorf("%s with %s: %t", c.pattern, c.address, got)
		}
	}
	// A way out of the allowed path is not allowed, and is denied.
	for _, a := range []string{"https://h.org/ok/../secret", "https://h.org/ok/%2e%2e/secret"} {
		if matchURL("https://h.org/ok/*", a, true) || !matchURL("https://h.org/secret", a, false) {
			t.Error(a)
		}
	}
}

func TestServerPolicy(t *testing.T) {
	env := func(name string) (string, bool) {
		return map[string]string{"HOME": "/h", "PORT": "1"}[name], name == "HOME" || name == "PORT"
	}
	stdio := func(cmd string, args ...string) ServerConfig { return ServerConfig{Command: cmd, Args: args} }
	web := func(u string) ServerConfig { return ServerConfig{URL: u} }
	for _, c := range []struct {
		what, allow, deny string
		cfg               ServerConfig
		managed, blocked  bool
	}{
		{"nothing set", "", "", stdio("x"), false, false},
		{"no server allowed", "[]", "", stdio("x"), false, true},
		{"the administrator's own", "[]", "", stdio("x"), true, false},
		{"the administrator's own, denied", "", `[{"serverName":"srv"}]`, stdio("x"), true, true},
		{"by name", `[{"serverName":"srv"}]`, "", stdio("x"), false, false},
		{"another name", `[{"serverName":"Srv"}]`, "", stdio("x"), false, true},
		{"by command", `[{"serverCommand":["npx","-y","a"]}]`, "", stdio("npx", "-y", "a"), false, false},
		{"one argument more", `[{"serverCommand":["npx","-y","a"]}]`, "", stdio("npx", "-y", "a", "b"), false, true},
		{"a name does not do beside a command", `[{"serverName":"srv"},{"serverCommand":["y"]}]`, "", stdio("x"), false, true},
		{"but does for an address", `[{"serverName":"srv"},{"serverCommand":["y"]}]`, "", web("https://a.org"), false, false},
		{"by address", `[{"serverUrl":"https://a.org/*"}]`, "", web("https://a.org/x"), false, false},
		{"by another address", `[{"serverName":"srv"},{"serverUrl":"https://a.org/*"}]`, "", web("https://b.org/x"), false, true},
		{"denied before allowed", `[{"serverName":"srv"}]`, `[{"serverCommand":["x"]}]`, stdio("x"), false, true},
		{"variables", `[{"serverCommand":["${HOME}/s"]}]`, "", stdio("/h/s"), false, false},
		{"variables of the server", "", `[{"serverUrl":"http://localhost:*/*"}]`, web("http://localhost:${PORT}/x"), false, true},
		{"a variable in an allowed address", `[{"serverUrl":"https://${HOME}/*"}]`, "", web("https://h/x"), false, true},
		{"two keys in one entry", `[{"serverName":"srv","serverCommand":["x"]}]`, "", stdio("x"), false, true},
		{"a wrong entry beside a good one", "", `[{"name":"srv"},7,{"serverName":"srv"}]`, stdio("x"), false, true},
	} {
		p := Policy{Lookup: env}
		if c.allow != "" {
			p.Listed, p.Allow = "settings.json", rules(t, c.allow)
		}
		if c.deny != "" {
			p.Deny = rules(t, c.deny)
		}
		why := p.Blocks(&Entry{Name: "srv", Config: c.cfg, Managed: c.managed}, env)
		if (why != "") != c.blocked {
			t.Errorf("%s: %q", c.what, why)
		}
	}
	// What is not understood is kept as it was written.
	text := `[{"name":"srv"},{"serverUrl":"https://a.org"}]`
	if back, err := json.Marshal(rules(t, text)); err != nil || string(back) != text {
		t.Errorf("%s %v", back, err)
	}
}
