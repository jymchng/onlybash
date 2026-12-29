package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// said is what a start says of the settings files, and what config check does.
func said(t *testing.T) (start, check string) {
	t.Helper()
	_, problems := CheckFiles()
	for _, p := range problems {
		for _, e := range p.Errors {
			check += e.Error() + "\n"
		}
	}
	return strings.Join(Limits(true, nil), "\n"), check
}

// startsIn is the mode of a new conversation, read both ways: for a turn and
// for the screen.
func startsIn(t *testing.T, dir string) core.PermissionMode {
	t.Helper()
	p, err := ReadTaskPermissions(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	a, _ := core.ParsePermissionMode(p.DefaultMode)
	b := core.PermissionMode("")
	if st.Permissions != nil {
		b, _ = core.ParsePermissionMode(st.Permissions.DefaultMode)
	}
	if a != b {
		t.Errorf("a turn has the mode %q, the screen %q", a, b)
	}
	return a
}

// Card #531: a managed value that cannot be read locks, and is named.
func TestManagedLocksFailClosed(t *testing.T) {
	bypass := func(p *PermissionSettings) bool { return p.DisableBypassPermissionsMode == "disable" }
	auto := func(p *PermissionSettings) bool { return p.DisableAutoMode == "disable" }
	for _, value := range []string{`true`, `false`, `"disabled"`, `"Disable"`, `"enable"`, `""`, `1`, `["disable"]`, `{}`, `"disable"`, `null`} {
		for _, k := range []struct {
			name, before, after string
			on                  func(*PermissionSettings) bool
		}{
			{"permissions.disableBypassPermissionsMode", `{"permissions":{"disableBypassPermissionsMode":`, `}}`, bypass},
			{"permissions.disableAutoMode", `{"permissions":{"disableAutoMode":`, `}}`, auto},
			{"disableAutoMode", `{"disableAutoMode":`, `}`, auto},
		} {
			dir := limitsHome(t, "", "", k.before+value+k.after)
			p, err := ReadTaskPermissions(dir, nil)
			if err != nil {
				t.Errorf("%s: %s: %v", k.name, value, err)
				continue
			}
			st, err := LoadSettings()
			if err != nil {
				t.Fatal(err)
			}
			want := value != "null"
			if k.on(p) != want || st.Permissions != nil && k.on(st.Permissions) != want || st.Permissions == nil && want {
				t.Errorf("%s: %s locks: %v, want %v", k.name, value, k.on(p), want)
			}
			start, check := said(t)
			if named := value != `"disable"` && value != "null"; strings.Contains(start, k.name+" in "+ManagedSettingsPath()) != named || strings.Contains(check, k.name) != named {
				t.Errorf("%s: %s: named at the start %q and by config check %q, want %v", k.name, value, start, check, named)
			}
		}
	}
}

// The other keys of the managed file that fail closed.
func TestManagedValuesThatCannotBeRead(t *testing.T) {
	st := func(t *testing.T, _ string) *Settings {
		s, err := LoadSettings()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	perms := func(t *testing.T, dir string) *PermissionSettings {
		p, err := ReadTaskPermissions(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	yes := func(b *bool) bool { return b != nil && *b }
	for _, c := range []struct {
		managed, key string
		holds        func(t *testing.T, dir string) bool
	}{
		{`{"allowManagedMcpServersOnly":"yes"}`, "allowManagedMcpServersOnly", func(*testing.T, string) bool { return ManagedOnly().AllowManagedMcpServersOnly }},
		{`{"allowManagedMcpServersOnly":"false"}`, "allowManagedMcpServersOnly", func(*testing.T, string) bool { return !ManagedOnly().AllowManagedMcpServersOnly }},
		{`{"allowManagedPermissionRulesOnly":1}`, "allowManagedPermissionRulesOnly", func(t *testing.T, d string) bool { return perms(t, d).ManagedRulesOnly }},
		{`{"disableBundledSkills":"on"}`, "disableBundledSkills", func(_ *testing.T, d string) bool { return BundledSkillsOff(d) }},
		{`{"disableSkillShellExecution":"true"}`, "disableSkillShellExecution", func(t *testing.T, d string) bool { return yes(st(t, d).DisableSkillShellExecution) }},
		{`{"disableWorkflows":[]}`, "disableWorkflows", func(t *testing.T, d string) bool { return yes(st(t, d).DisableWorkflows) }},
		{`{"disableWebUI":"x"}`, "disableWebUI", func(t *testing.T, d string) bool { return yes(st(t, d).DisableWebUI) }},
		{`{"disableAllHooks":"true"}`, "disableAllHooks", func(t *testing.T, _ string) bool {
			h, err := ReadHookSettings(ManagedSettingsPath())
			return err == nil && h.DisableAllHooks == nil
		}},
		{`{"allowManagedHooksOnly":"yes"}`, "allowManagedHooksOnly", func(*testing.T, string) bool {
			h, _ := ReadHookSettings(ManagedSettingsPath())
			return string(h.AllowManagedHooksOnly) == "true"
		}},
		{`{"allowedHttpHookUrls":"https://x.org"}`, "allowedHttpHookUrls", func(*testing.T, string) bool {
			h, _ := ReadHookSettings(ManagedSettingsPath())
			return string(h.AllowedHTTPHookURLs) == "[]"
		}},
		{`{"strictPluginOnlyCustomization":"skills"}`, "strictPluginOnlyCustomization", func(*testing.T, string) bool { return PluginOnly(LockSkills) && PluginOnly(LockHooks) }},
		{`{"allowedMcpServers":"none"}`, "allowedMcpServers", func(*testing.T, string) bool { a := ManagedOnly().AllowedMcpServers; return a != nil && len(*a) == 0 }},
		{`{"allowedChannelPlugins":true}`, "allowedChannelPlugins", func(*testing.T, string) bool {
			a := ManagedOnly().AllowedChannelPlugins
			return a != nil && len(*a) == 0
		}},
		{`{"allowedChannelPlugins":[1,{"marketplace":"m","plugin":"p"}]}`, "allowedChannelPlugins", func(*testing.T, string) bool {
			a := ManagedOnly().AllowedChannelPlugins
			return a != nil && len(*a) == 1
		}},
		{`{"strictKnownMarketplaces":"none"}`, "strictKnownMarketplaces", func(*testing.T, string) bool {
			a := ManagedOnly().StrictKnownMarketplaces
			return a != nil && len(*a) == 0
		}},
		{`{"permissions":{"blockReadsOutsideWorkingDirectories":"yes"}}`, "permissions.blockReadsOutsideWorkingDirectories", func(t *testing.T, d string) bool { return perms(t, d).BlockReads }},
		{`{"permissions":{"blockWritesOutsideWorkingDirectories":0}}`, "permissions.blockWritesOutsideWorkingDirectories", func(t *testing.T, d string) bool { return perms(t, d).BlockWrites }},
		{`{"permissions":{"denyInsteadOfPrompting":"yes"}}`, "permissions.denyInsteadOfPrompting", func(t *testing.T, d string) bool { return perms(t, d).DenyInsteadOfPrompting }},
		{`{"permissions":{"deny":"Bash(rm *)","allow":["Bash(ls)"],"additionalDirectories":["/x"]}}`, "permissions.deny", func(t *testing.T, d string) bool {
			p := perms(t, d)
			return len(p.Allow) == 0 && len(p.AdditionalDirectories) == 0
		}},
		{`{"permissions":{"ask":["Bash(rm *)",5],"allow":["Bash(ls)"]}}`, "permissions.ask", func(t *testing.T, d string) bool {
			p := perms(t, d)
			return len(p.Allow) == 0 && slices.Equal(p.Ask, []string{"Bash(rm *)"})
		}},
		{`{"permissions":{"allow":["Bash(ls)",5],"deny":["Bash(rm *)"]}}`, "permissions.allow", func(t *testing.T, d string) bool {
			p := perms(t, d)
			return slices.Equal(p.Allow, []string{"Bash(ls)"}) && slices.Equal(p.Deny, []string{"Bash(rm *)"})
		}},
		{`{"autoMode":{"hard_deny":"push","allow":["a"],"environment":["b"]}}`, "autoMode.hard_deny", func(t *testing.T, d string) bool {
			a := perms(t, d).AutoMode
			return len(a.Allow) == 0 && len(a.Environment) == 0
		}},
		{`{"autoMode":{"classifyAllShell":"yes"}}`, "autoMode.classifyAllShell", func(t *testing.T, d string) bool { return perms(t, d).AutoMode.ClassifyAllShell }},
	} {
		dir := limitsHome(t, "", "", c.managed)
		if !c.holds(t, dir) {
			t.Errorf("%s does not hold", c.managed)
		}
		start, check := said(t)
		if !strings.Contains(start, c.key+" in "+ManagedSettingsPath()+" has a value that cannot be read") || !strings.Contains(check, c.key+": ") {
			t.Errorf("%s: at the start %q, by config check %q", c.managed, start, check)
		}
		if data, _ := ReadSettingsFile(ManagedSettingsPath()); CheckSettingsFile(ManagedSettingsPath(), data) != nil {
			t.Errorf("%s: doctor calls the file invalid", c.managed)
		}
	}
	// What is not in the list stops the start, as before.
	for _, managed := range []string{`{"permissions":"none"}`, `{"deniedModels":"x"}`, `{"availableModels":"x"}`, `{"sandbox":{"mode":5}}`, `{"disableAutoMode":true`} {
		dir := limitsHome(t, "", "", managed)
		_, a := ReadTaskPermissions(dir, nil)
		_, b := LoadSettings()
		if a == nil || b == nil {
			t.Errorf("%s: %v, %v", managed, a, b)
		}
	}
}

// In a person's own file a wrong word locks nothing, is named, and does not
// take back what another file says.
func TestOwnLocksAreNamed(t *testing.T) {
	const right = `{"permissions":{"disableBypassPermissionsMode":"disable","disableAutoMode":"disable"}}`
	const wrong = `{"permissions":{"disableBypassPermissionsMode":"disabled","disableAutoMode":"enable"}}`
	dir := limitsHome(t, wrong, "", "")
	p, err := ReadTaskPermissions(dir, nil)
	if err != nil || p.DisableAutoMode == "disable" || p.DisableBypassPermissionsMode == "disable" {
		t.Errorf("%+v %v", p, err)
	}
	start, check := said(t)
	for _, k := range []string{"permissions.disableBypassPermissionsMode", "permissions.disableAutoMode"} {
		if !strings.Contains(start, k+" in "+SettingsPath()+" has no effect") || !strings.Contains(check, k) {
			t.Errorf("%s: at the start %q, by config check %q", k, start, check)
		}
	}
	for _, v := range []string{`true`, `"on"`} {
		limitsHome(t, `{"disableAutoMode":`+v+`}`, "", "")
		if start, check = said(t); !strings.Contains(start, "disableAutoMode in "+SettingsPath()+" has no effect") || !strings.Contains(check, "disableAutoMode") {
			t.Errorf("%s: at the start %q, by config check %q", v, start, check)
		}
		if SetSetting("disableAutoMode", v) == nil {
			t.Errorf("config set takes %s", v)
		}
	}

	dir = limitsHome(t, right, wrong, "")
	trustFolder(t, dir)
	p, err = ReadTaskPermissions(dir, nil)
	if err != nil || p.DisableAutoMode != "disable" || p.DisableBypassPermissionsMode != "disable" {
		t.Errorf("a wrong word in a later file undoes the lock: %+v %v", p, err)
	}
	st, err := LoadSettings()
	if err != nil || st.Permissions.DisableAutoMode != "disable" || st.Permissions.DisableBypassPermissionsMode != "disable" {
		t.Errorf("a wrong word in a later file undoes the lock on the screen: %v", err)
	}
}

// A mode that does not exist starts in manual, or in the stricter mode of
// another file, and is named.
func TestUnknownDefaultMode(t *testing.T) {
	mode := func(m string) string { return `{"permissions":{"defaultMode":` + m + `}}` }
	for _, c := range []struct {
		user, local, managed string
		want                 core.PermissionMode
	}{
		{user: mode(`"paln"`), want: core.PermManual},
		{user: mode(`"plan"`), local: mode(`"x"`), want: core.PermPlan},
		{user: mode(`"acceptEdits"`), local: mode(`"x"`), want: core.PermManual},
		{user: mode(`"x"`), managed: mode(`"plan"`), want: core.PermPlan},
		{managed: mode(`"paln"`), want: core.PermManual},
		{managed: mode(`5`), want: core.PermManual},
		{managed: mode(`""`), want: core.PermManual},
		{user: mode(`"plan"`), managed: mode(`"x"`), want: core.PermManual}, // the administrator's counts, as "default"
		{user: mode(`"plan"`), managed: mode(`null`), want: core.PermPlan},
		{user: `{}`, want: ""},
	} {
		dir := limitsHome(t, c.user, c.local, c.managed)
		if c.local != "" {
			trustFolder(t, dir)
		}
		if got := startsIn(t, dir); got != c.want {
			t.Errorf("%+v starts in %q", c, got)
		}
		wrong := strings.Contains(c.user+c.local+c.managed, `"x"`) || strings.Contains(c.user+c.managed, "paln") || strings.Contains(c.managed, "5") || strings.Contains(c.managed, `""`)
		if start, check := said(t); strings.Contains(start, "permissions.defaultMode in ") != wrong || strings.Contains(check, "permissions.defaultMode") != wrong {
			t.Errorf("%+v: at the start %q, by config check %q", c, start, check)
		}
	}
}

// A minimum that is no version does not count, and is named.
func TestRequiredMinimumVersionIsAVersion(t *testing.T) {
	for v, wrong := range map[string]bool{"newest": true, "1.2": true, "1.2.3": false, "v1.2.3-rc1": false} {
		limitsHome(t, "", "", `{"requiredMinimumVersion":"`+v+`"}`)
		if start, _ := said(t); strings.Contains(start, "requiredMinimumVersion in "+ManagedSettingsPath()+" has no effect") != wrong {
			t.Errorf("%s: %q", v, start)
		}
	}
}
