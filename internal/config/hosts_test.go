package config

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestHostListed(t *testing.T) {
	for _, c := range []struct {
		entry, yes, no string // host/port
	}{
		{"example.com", "example.com/443 EXAMPLE.com./80", "www.example.com/443 example.com.evil/443 anexample.com/1"},
		{"*.example.com", "a.example.com/443 a.b.example.com/1", "example.com/443 anexample.com/443"},
		{"Example.com.:443", "example.com/443", "example.com/80"},
		{"127.0.0.1:3000", "127.0.0.1/3000 ::ffff:127.0.0.1/3000", "127.0.0.1/3001"},
		{"[::1]:443", "::1/443 [::1]/443", "::1/80"},
		{"[::1]", "::1/443 0:0:0:0:0:0:0:1/80", "::2/443"},
	} {
		for want, list := range map[bool]string{true: c.yes, false: c.no} {
			for _, h := range strings.Fields(list) {
				host, port, _ := strings.Cut(h, "/")
				n := uint16(0)
				for _, d := range port {
					n = n*10 + uint16(d-'0')
				}
				if got := HostListed([]string{c.entry}, CleanHost(host), n); got != want {
					t.Errorf("%s and %s: %t", c.entry, h, got)
				}
			}
		}
	}
	for _, bad := range []string{"", "*", "example.*", "a*.com", "https://example.com", "example.com/x", "example.com:0", "example.com:https", "*.127.0.0.1", "a b", "u@h"} {
		if _, _, _, ok := hostEntry(bad); ok {
			t.Errorf("%q was taken", bad)
		}
	}
}

// Denied hosts of every layer count; a project's lists do not.
func TestSandboxHostLayers(t *testing.T) {
	net := func(allow, deny string) string {
		return `{"sandbox":{"mode":"workspace-write","network":{"allowedDomains":["` + allow + `"],"deniedDomains":["` + deny + `"]}}}`
	}
	user, _, _ := sandboxFiles(t, net("u.test", "ud.test"), net("p.test", "pd.test"), net("m.test", "md.test"))
	s, err := SandboxSetting()
	if err != nil || strings.Join(s.Network.AllowedDomains, " ") != "u.test m.test" || strings.Join(s.Network.DeniedDomains, " ") != "ud.test md.test" {
		t.Errorf("%+v %v", s, err)
	}
	flag := parseFlag(t, net("f.test", "fd.test"))
	if FlagProblem(flag) == nil {
		t.Error("--settings may allow a host")
	}
	if s, err = SandboxSetting(flag); err != nil || slices.Contains(s.Network.AllowedDomains, "f.test") || !slices.Contains(s.Network.DeniedDomains, "fd.test") {
		t.Errorf("--settings: %+v %v", s, err)
	}
	// "Always" goes into the person's own file, whatever turned the sandbox on.
	for _, before := range []string{``, `{"sandbox":{"enabled":true}}`, `{"sandbox":{"mode":"read-only","network":{"allowedDomains":["a.test"]}}}`} {
		if before == "" {
			_ = os.Remove(user)
		} else if err := os.WriteFile(user, []byte(before), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := AllowSandboxHost("new.test"); err != nil {
				t.Fatal(err)
			}
		}
		s, err := SandboxSettingIn([]string{"."})
		n := 0
		for _, h := range s.Network.AllowedDomains {
			if h == "new.test" {
				n++
			}
		}
		if err != nil || n != 1 {
			t.Errorf("%s: %+v %v", before, s, err)
		}
	}
}
