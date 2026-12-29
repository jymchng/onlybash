package config

import (
	"strings"
	"testing"
)

// Card #488: strictAllowlist closes every host that is not listed, from the
// person's own settings, the managed ones or --settings, and none of them
// can take it back. allowManagedDomainsOnly counts in the managed file alone.
func TestClosedHosts(t *testing.T) {
	net := func(more string) string { return `{"sandbox":{"mode":"workspace-write","network":{` + more + `}}}` }
	const strict, open, only = `"strictAllowlist":true`, `"strictAllowlist":false`, `"allowManagedDomainsOnly":true`
	for name, c := range map[string]struct {
		user, project, managed, flag string
		by, allowed                  string
	}{
		"nobody":                {user: net(`"allowedDomains":["u.test"]`), allowed: "u.test"},
		"user":                  {user: net(strict + `,"allowedDomains":["u.test"]`), by: "strictAllowlist in USER", allowed: "u.test"},
		"user, flag says no":    {user: net(strict), flag: net(open), by: "strictAllowlist in USER"},
		"managed, user says no": {user: net(open + `,"allowedDomains":["u.test"]`), managed: net(strict), by: "strictAllowlist in MANAGED", allowed: "u.test"},
		"flag":                  {user: net(`"allowedDomains":["u.test"]`), flag: net(strict), by: "strictAllowlist in --settings", allowed: "u.test"},
		"flag turns it on":      {flag: net(strict + `,"allowedDomains":["f.test"]`), by: "strictAllowlist in --settings", allowed: "f.test"},
		"project":               {user: net(``), project: net(strict + `,"allowedDomains":["p.test"]`)},
		"project says no":       {user: net(strict), project: net(open + `,"allowedDomains":["p.test"]`), by: "strictAllowlist in USER"},
		"managed only": {user: net(`"allowedDomains":["u.test"]`), managed: net(only + `,"allowedDomains":["m.test"]`),
			by: "allowManagedDomainsOnly in MANAGED", allowed: "m.test"},
		"managed only, the user says no": {user: net(`"allowManagedDomainsOnly":false,"allowedDomains":["u.test"]`), managed: net(only), by: "allowManagedDomainsOnly in MANAGED"},
		"managed only, with its WebFetch rules": {user: `{"permissions":{"allow":["WebFetch(domain:u.test)"]},"sandbox":{"mode":"workspace-write"}}`,
			managed: `{"permissions":{"allow":["WebFetch(domain:W.test)","WebFetch(domain:*)","WebFetch","Bash(ls)"]},"sandbox":{"mode":"workspace-write","network":{` + only + `}}}`,
			by:      "allowManagedDomainsOnly in MANAGED", allowed: "w.test"},
		"managed only, the sandbox on by the flag": {managed: `{"sandbox":{"mode":"off","network":{` + only + `,"allowedDomains":["m.test"]}}}`,
			flag: net(`"allowedDomains":["f.test"]`), by: "allowManagedDomainsOnly in MANAGED", allowed: "m.test"},
		"Claude Code's object, on by the flag": {managed: `{"sandbox":{"network":{` + only + `,"allowedDomains":["m.test"]}}}`,
			flag: net(`"allowedDomains":["f.test"]`), by: "allowManagedDomainsOnly in MANAGED", allowed: "m.test"},
		"managed key of a user":     {user: net(only + `,"allowedDomains":["u.test"]`), allowed: "u.test"},
		"managed key of --settings": {user: net(`"allowedDomains":["u.test"]`), flag: net(only), allowed: "u.test"},
	} {
		t.Run(name, func(t *testing.T) {
			limitsHome(t, c.user, c.project, c.managed)
			var flag []*Settings
			if c.flag != "" {
				flag = append(flag, parseFlag(t, c.flag))
			}
			s, err := SandboxSetting(flag...)
			if err != nil || !s.On() {
				t.Fatalf("%+v %v", s, err)
			}
			by := strings.NewReplacer("USER", SettingsPath(), "MANAGED", ManagedSettingsPath()).Replace(c.by)
			if by != "" {
				by = "sandbox.network." + by
			}
			if got := s.Network.ClosedBy(); got != by {
				t.Errorf("closed by %q, want %q", got, by)
			}
			if got := HostsClosedBy(nil, flag...); got != by {
				t.Errorf("HostsClosedBy %q, want %q", got, by)
			}
			if got := strings.Join(s.Network.AllowedDomains, " "); got != c.allowed {
				t.Errorf("allowed %q, want %q", got, c.allowed)
			}
		})
	}
}

// Where commands would run without a sandbox, the hosts would be open.
func TestClosedHostsNeedTheSandbox(t *testing.T) {
	for more, missing := range map[string]bool{
		``: true, `,"network":{"strictAllowlist":true}`: false, `,"network":{"strictAllowlist":true},"failIfUnavailable":false`: true,
	} {
		limitsHome(t, `{"sandbox":{"enabled":true`+more+`}}`, "", "")
		if s, err := SandboxSetting(); err != nil || s.MayBeMissing() != missing {
			t.Errorf("%s: %+v %v", more, s, err)
		}
	}
}

// The sandbox is turned on in one place and the hosts are closed in another, in
// every combination: then no command may run without a sandbox. A false that
// a person wrote may still say so, one that only "enabled" stands for may not.
func TestClosedHostsNeedTheSandboxTurnedOnElsewhere(t *testing.T) {
	const enabled, written = `"enabled":true`, `"enabled":true,"failIfUnavailable":false`
	const strict, only = `"network":{"strictAllowlist":true}`, `"network":{"allowManagedDomainsOnly":true}`
	places := []string{"user", "managed", "flag"}
	at := func(set map[string][]string, place string) string {
		if len(set[place]) == 0 {
			return ""
		}
		return `{"sandbox":{` + strings.Join(set[place], ",") + `}}`
	}
	for _, on := range places {
		for _, closes := range places {
			for _, key := range []string{strict, only, `"mode":"off",` + strict, `"network":{}`} {
				for _, by := range []string{enabled, written} {
					if on == closes && strings.HasPrefix(key, `"mode"`) {
						continue
					}
					set := map[string][]string{on: {by}}
					set[closes] = append(set[closes], key)
					limitsHome(t, at(set, "user"), "", at(set, "managed"))
					var flag []*Settings
					if text := at(set, "flag"); text != "" {
						raw, err := parseFlag(t, text).TaskFlag() // as the task carries it
						if err != nil {
							t.Fatal(err)
						}
						f, err := ParseTaskFlag(raw, false)
						if err != nil {
							t.Fatalf("%s: %v", raw, err)
						}
						flag = append(flag, f)
					}
					closed := strings.Contains(key, "strict") || key == only && closes == "managed"
					s, err := SandboxSetting(flag...)
					if err != nil || !s.On() || s.Network.Closed() != closed || s.MayBeMissing() != (!closed || by == written) {
						t.Errorf("%s in %s, %s in %s: %+v %v", by, on, key, closes, s, err)
					}
				}
			}
		}
	}
}

// Of two that turn the sandbox on, one with a written false: the other did not
// say so.
func TestClosedHostsOneSaysMayBeMissing(t *testing.T) {
	const strict, written = `{"sandbox":{"enabled":true,"network":{"strictAllowlist":true}}}`, `{"sandbox":{"enabled":true,"failIfUnavailable":false}}`
	for _, c := range [][2]string{{strict, written}, {written, strict}} {
		limitsHome(t, c[0], "", c[1])
		if s, err := SandboxSetting(); err != nil || s.MayBeMissing() {
			t.Errorf("%v: %+v %v", c, s, err)
		}
	}
}

// What does nothing where it stands is named with its file.
func TestClosedHostsIgnored(t *testing.T) {
	for _, form := range []string{`{"sandbox":{"mode":"workspace-write","network":{KEY}}}`, `{"sandbox":{"enabled":true,"network":{KEY}}}`, `{"sandbox":{"network":{KEY}}}`} {
		for _, key := range []string{"strictAllowlist", "allowManagedDomainsOnly"} {
			set := strings.Replace(form, "KEY", `"`+key+`":true`, 1)
			dir := limitsHome(t, "", set, "")
			if got := Limits(true, nil); len(got) != 1 || !strings.HasPrefix(got[0], "sandbox.network."+key+" in "+LocalProjectSettingsPath(dir)+" has no effect") {
				t.Errorf("project, %s: %q", set, got)
			}
			limitsHome(t, set, "", "")
			if got := Limits(true, nil); (len(got) == 1) != (key == "allowManagedDomainsOnly") || len(got) > 1 {
				t.Errorf("user, %s: %q", set, got)
			}
			limitsHome(t, "", "", set)
			if got := Limits(true, nil); len(got) != 0 {
				t.Errorf("managed, %s: %q", set, got)
			}
		}
	}
}
