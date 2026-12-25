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
