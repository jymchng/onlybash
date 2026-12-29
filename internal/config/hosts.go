package config

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// SandboxNetwork is settings "sandbox.network", as Claude Code has it: which
// hosts sandboxed commands may connect to while the network is not on as a
// whole (sandboxNetwork). An entry is a host, *.host for what is below it, or
// an address, with :port for one port only.
type SandboxNetwork struct {
	AllowedDomains []string `json:"allowedDomains,omitempty"`
	DeniedDomains  []string `json:"deniedDomains,omitempty"`
	// StrictAllowlist refuses every host that is not allowed and asks
	// nobody. True in the person's settings, the managed ones or --settings
	// stays true; a project's says nothing.
	StrictAllowlist bool `json:"strictAllowlist,omitempty"`
	// AllowManagedDomainsOnly does the same, and only what the managed
	// settings allow counts. Read in the managed settings alone.
	AllowManagedDomainsOnly bool `json:"allowManagedDomainsOnly,omitempty"`

	from string // the file of the key that closes the hosts
}

// Closed reports that only listed hosts can be reached, and nobody is asked.
func (n *SandboxNetwork) Closed() bool { return n.StrictAllowlist || n.AllowManagedDomainsOnly }

// ClosedBy names the key that closes the hosts, with its file; "" when they
// are not closed.
func (n *SandboxNetwork) ClosedBy() string {
	key := "strictAllowlist"
	switch {
	case !n.Closed():
		return ""
	case n.AllowManagedDomainsOnly:
		key = "allowManagedDomainsOnly"
	}
	return "sandbox.network." + key + " in " + n.from
}

// closeAs closes the hosts of n when a or b does. b goes before.
func (n *SandboxNetwork) closeAs(a, b *SandboxNetwork) {
	by := a
	if b.AllowManagedDomainsOnly || b.Closed() && !a.AllowManagedDomainsOnly {
		by = b
	}
	n.StrictAllowlist = a.StrictAllowlist || b.StrictAllowlist
	n.AllowManagedDomainsOnly = a.AllowManagedDomainsOnly || b.AllowManagedDomainsOnly
	n.from = by.from
}

// readFrom notes where n was read. managed are the managed settings, nil for
// another source: there allowManagedDomainsOnly does nothing.
func (n *SandboxNetwork) readFrom(source string, managed *Settings) {
	n.from = source
	if managed == nil {
		n.AllowManagedDomainsOnly = false
	}
	if !n.AllowManagedDomainsOnly || managed.Permissions == nil {
		return
	}
	for _, rule := range managed.Permissions.Allow { // as in Claude Code, these are its list too
		host, ok := strings.CutPrefix(rule, "WebFetch(domain:")
		if host, end := strings.CutSuffix(host, ")"); ok && end {
			if _, _, _, ok := hostEntry(host); ok {
				n.AllowedDomains = appendNew(slices.Clone(n.AllowedDomains), strings.ToLower(host))
			}
		}
	}
}

// HostsClosedBy is ClosedBy of the sandbox that a run in dirs has or would
// have. Settings that cannot be read stop every run, so they close nothing.
func HostsClosedBy(dirs []string, flag ...*Settings) string {
	s, err := mergedSandbox(settleTries, dirs, flag...)
	if err != nil || s == nil {
		return ""
	}
	return s.Network.ClosedBy()
}

// CleanHost is a host as entries are compared: in lower case, without the dot
// that ends a full name and without the brackets of an address.
func CleanHost(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return a.Unmap().String()
	}
	return host
}

// hostEntry takes an entry apart. port is 0 for every port; ok is false for
// one that would match nothing.
func hostEntry(e string) (host string, below bool, port uint16, ok bool) {
	host = e
	if i := strings.LastIndexByte(e, ':'); i >= 0 && (strings.Count(e, ":") == 1 || strings.HasSuffix(e[:i], "]")) {
		n, err := strconv.ParseUint(e[i+1:], 10, 16)
		if err != nil || n == 0 {
			return "", false, 0, false
		}
		host, port = e[:i], uint16(n)
	}
	host, below = strings.CutPrefix(host, "*.")
	host = CleanHost(host)
	if _, err := netip.ParseAddr(host); err == nil {
		return host, below, port, !below
	}
	return host, below, port, host != "" && !strings.ContainsAny(host, "*/:@[]? \t\r\n")
}

// HostListed reports whether an entry of list covers host, which is clean.
func HostListed(list []string, host string, port uint16) bool {
	return slices.ContainsFunc(list, func(e string) bool {
		name, below, only, ok := hostEntry(e)
		switch {
		case !ok || only != 0 && only != port:
			return false
		case below:
			return strings.HasSuffix(host, "."+name)
		}
		return host == name
	})
}

// AllowSandboxHost adds a host to the person's own sandbox.network.allowedDomains.
func AllowSandboxHost(host string) error {
	return editSettingsAt(SettingsPath(), "sandbox.network.allowedDomains", func(raw map[string]any) {
		at := raw
		for _, k := range []string{"sandbox", "network"} {
			next, _ := at[k].(map[string]any)
			if next == nil {
				next = map[string]any{}
				if k == "sandbox" { // turned on elsewhere, with /sandbox or --settings
					next["mode"] = sandboxOff
				}
				at[k] = next
			}
			at = next
		}
		list, _ := at["allowedDomains"].([]any)
		if !slices.Contains(list, any(host)) {
			at["allowedDomains"] = append(list, host)
		}
	})
}
