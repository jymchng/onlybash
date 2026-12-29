package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func limitsHome(t *testing.T, user, project, managed string) (dir string) {
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(dir)
	for path, body := range map[string]string{SettingsPath(): user, LocalProjectSettingsPath(dir): project, ManagedSettingsPath(): managed} {
		if body == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Card #393: a restriction that does nothing here is said, with its file; a
// key about the look, and a value that restricts nothing, is not.
func TestLimitsAreSaid(t *testing.T) {
	for _, c := range []struct{ settings, want string }{
		{`{"maxEffortLevel":"lowest"}`, "maxEffortLevel"},
		{`{"modelSettings":{"m":{"maxEffortLevel":"none"}}}`, "modelSettings.m.maxEffortLevel"},
		{`{"allowedMcpServers":[{"serverName":"x"},{"serverName":"x","serverUrl":"y"}]}`, "allowedMcpServers[1]"},
		{`{"deniedMcpServers":["x"]}`, "deniedMcpServers[0]"},
		{`{"allowManagedMcpServersOnly":true}`, "allowManagedMcpServersOnly"},
		{`{"strictKnownMarketplaces":[]}`, "strictKnownMarketplaces"},
		{`{"blockedMarketplaces":[{"source":"github","repo":"a/b"}]}`, "blockedMarketplaces"},
		{`{"requiredMaximumVersion":"1.0.0"}`, "requiredMaximumVersion"},
		{`{"allowManagedPermissionRulesOnly":true}`, "allowManagedPermissionRulesOnly"},
		{`{"strictPluginOnlyCustomization":["hooks"]}`, "strictPluginOnlyCustomization"},
		{`{"maxEffortLevel":"low","modelSettings":{"m":{"maxEffortLevel":"max"}},"allowedMcpServers":[],"deniedMcpServers":[{"serverName":"x"}],
		   "permissions":{"blockReadsOutsideWorkingDirectories":true,"blockWritesOutsideWorkingDirectories":true}}`, ""},
		{`{"sandbox":{"enabled":true,"network":{"allowedDomains":["x.org"],"deniedDomains":["y.x.org"]}}}`, ""},
		{`{"sandbox":{"enabled":true,"network":{"allowedDomains":["x.*"]}}}`, "sandbox.network x.*"},
		{`{"sandbox":{"enabled":true,"network":{"strictAllowlist":true}}}`, ""},
		{`{"sandbox":{"enabled":true,"network":{"allowLocalBinding":true}}}`, "sandbox.network.allowLocalBinding"},
		{`{"sandbox":{"enabled":true,"filesystem":{"denyRead":["*.key"]}}}`, "sandbox.filesystem *.key"},
		{`{"deniedModels":["x"]}`, "deniedModels"},
		{`{"requiredMinimumVersion":"9.0.0"}`, "requiredMinimumVersion"},
		{`{"maxEffortLevel":"max","deniedMcpServers":[],"allowManagedPermissionRulesOnly":false,"strictPluginOnlyCustomization":false,
		   "permissions":{"blockReadsOutsideWorkingDirectories":false},"sandbox":{"enabled":false,"network":{"allowedDomains":[]}}}`, ""},
		{`{"spinnerTipsEnabled":false,"viewMode":"x","outputStyle":"y","disableAutoMode":"disable","disableBundledSkills":true,"availableModels":["m"]}`, ""},
	} {
		limitsHome(t, c.settings, "", "")
		got := Limits(true, nil)
		if c.want == "" {
			if len(got) > 0 {
				t.Errorf("%s: %q", c.settings, got)
			}
		} else if len(got) != 1 || !strings.HasPrefix(got[0], c.want+" in "+SettingsPath()+" ") {
			t.Errorf("%s: %q", c.settings, got)
		}
		if _, err := LoadSettings(); err != nil {
			t.Errorf("%s does not load: %v", c.settings, err)
		}
	}
	limitsHome(t, "", `{"allowManagedPermissionRulesOnly":true}`, `{"strictKnownMarketplaces":[],"deniedModels":["x"],"requiredMinimumVersion":"9.0.0"}`)
	if got := Limits(true, nil); len(got) != 1 || !strings.Contains(got[0], LocalSettingsFile) {
		t.Errorf("project and managed: %q", got)
	}
	if got := Limits(true, []string{SourceUser}); len(got) != 0 {
		t.Errorf("a file that is not read: %q", got)
	}
	if MinimumVersion() != "9.0.0" {
		t.Errorf("minimum version %q", MinimumVersion())
	}
}

// Claude Code takes disableAutoMode at the top too.
func TestDisableAutoModeAtTheTop(t *testing.T) {
	for _, s := range []string{`{"disableAutoMode":"disable"}`, `{"disableAutoMode":"disable","permissions":{"deny":["WebSearch"]}}`} {
		dir := limitsHome(t, s, "", "")
		p, err := ReadTaskPermissions(dir, nil)
		if err != nil || p.DisableAutoMode != "disable" || strings.Contains(s, "deny\"") && len(p.Deny) != 1 {
			t.Errorf("%s: %+v %v", s, p, err)
		}
	}
}

func TestBundledSkillsOff(t *testing.T) {
	if BundledSkillsOff(limitsHome(t, `{}`, "", "")) {
		t.Error("off without the setting")
	}
	if !BundledSkillsOff(limitsHome(t, "", `{"disableBundledSkills":true}`, `{"disableBundledSkills":false}`)) {
		t.Error("true in any file counts")
	}
}

// Claude Code's sandbox.enabled turns this sandbox on, from the person's own
// settings; without failIfUnavailable commands run where there is none.
func TestSandboxEnabled(t *testing.T) {
	abs := filepath.ToSlash(t.TempDir())
	limitsHome(t, `{"sandbox":{"enabled":true,"allowUnsandboxedCommands":false,"filesystem":{"denyRead":["~/.ssh/**","//`+strings.TrimPrefix(abs, "/")+`"],"allowWrite":["/","./x"],"allowRead":[".","~/.aws"]},"credentials":{"preset":"none","files":[]}}}`, "", "")
	s, err := SandboxSetting()
	if err != nil || s.ModeName() != "workspace-write" || !s.MayBeMissing() || s.UnsandboxedAllowed() || s.AutoAllowed() ||
		s.Filesystem.DenyRead[0] != "~/.ssh" || len(s.Filesystem.AllowWrite) != 0 || len(s.Filesystem.AllowRead) != 1 || s.HidesLogins() {
		t.Fatalf("%+v %v", s, err)
	}
	for settings, want := range map[string][3]string{ // mode, may be missing, user and managed
		`user`:    {"workspace-write", "false", ""},
		`managed`: {"read-only", "false", ""},
	} {
		user, managed := `{"sandbox":{"enabled":true,"failIfUnavailable":true}}`, `{}`
		if settings == "managed" {
			user, managed = `{"sandbox":{"enabled":true}}`, `{"sandbox":{"mode":"read-only"}}`
		}
		limitsHome(t, user, "", managed)
		s, err := SandboxSetting()
		if err != nil || s.ModeName() != want[0] || s.MayBeMissing() {
			t.Errorf("%s: %+v %v", settings, s, err)
		}
	}
	for _, off := range []string{`{}`, `{"sandbox":{"enabled":false,"failIfUnavailable":true}}`, `{"sandbox":{"network":{}}}`} {
		limitsHome(t, off, `{"sandbox":{"enabled":true}}`, "")
		if s, err := SandboxSetting(); err != nil || s.On() {
			t.Errorf("%s: %+v %v", off, s, err)
		}
	}
}

func TestAllowedModels(t *testing.T) {
	for _, c := range []struct{ allow, deny, yes, no string }{
		{"", "", "anything", ""},
		{"gpt-*,exact-one", "", "gpt-a exact-one", "exact-one-b other"},
		{"sonnet,claude-opus-5", "", "claude-sonnet-4-6 claude-opus-5 claude-opus-5-5 us.anthropic.claude-opus-5-5-v1:0 anthropic/claude-sonnet-5.6", "claude-haiku-4-5 claude-opus-50 gpt-sonnet"},
		{"sonnet,claude-sonnet-4-5", "", "claude-sonnet-4-5-20250929", "claude-sonnet-5"},
		{"", "opus", "claude-sonnet-5", "claude-opus-5 anthropic/claude-opus-5.5"},
		{"opus", "claude-opus-5-5", "claude-opus-5", "claude-opus-5-5 claude-opus-5-5-20260601 claude-opus-5-5@20260601"},
		{"", "claude-opus-5-0,gpt-5", "claude-opus-5-5 gpt-50", "claude-opus-5 claude-opus-5-20260101 gpt-5 gpt-5-mini"},
	} {
		st := &Settings{}
		if c.allow != "" {
			st.AvailableModels = strings.Split(c.allow, ",")
		}
		if c.deny != "" {
			st.DeniedModels = strings.Split(c.deny, ",")
		}
		yes, no := strings.Fields(c.yes), strings.Fields(c.no)
		if got := st.AllowedModels(slices.Concat(yes, no)); !slices.Equal(got, yes) {
			t.Errorf("allow %q deny %q: %v", c.allow, c.deny, got)
		}
	}
}

func TestModelSettings(t *testing.T) {
	for _, c := range []struct{ user, project, managed, want string }{
		{`{"availableModels":["a","b"]}`, `{"availableModels":["b","c"]}`, "", "b"},
		{`{}`, `{"availableModels":["b","c"]}`, "", "b c"},
		{`{"availableModels":["b"]}`, `{"availableModels":["c"]}`, "", "b"},
		{`{"availableModels":["a"]}`, `{"availableModels":["b"]}`, `{"availableModels":["z"]}`, "z"},
	} {
		dir := limitsHome(t, c.user, c.project, c.managed)
		t.Chdir(t.TempDir()) // the daemon is not in the project
		st, err := ModelSettings(dir)
		if err != nil || strings.Join(st.AvailableModels, " ") != c.want {
			t.Errorf("%+v: %v %v", c, st.AvailableModels, err)
		}
	}
}

// Card #393: --settings is a layer like the files, and deniedModels counts in
// the managed one alone.
func TestLimitsOfTheSettingsFlag(t *testing.T) {
	limitsHome(t, `{"deniedModels":["a"]}`, "", `{"deniedModels":["b"]}`)
	st, err := LoadSettings()
	if err != nil || !slices.Equal(st.AllowedModels([]string{"a", "b"}), []string{"a"}) {
		t.Fatalf("%v %v", st.DeniedModels, err)
	}
	var flag Settings
	if err := decodeSettings([]byte(`{"requiredMaximumVersion":"1.0.0","disableAutoMode":"disable","disableBundledSkills":true,"spinnerTipsEnabled":false,"sandbox":{"enabled":true}}`), &flag); err != nil {
		t.Fatal(err)
	}
	raw, err := flag.TaskFlag()
	if err != nil {
		t.Fatal(err)
	}
	task, err := ParseTaskFlag(raw, false)
	if err != nil || task.Permissions.DisableAutoMode != "disable" || !BundledSkillsOff("", task) || !task.Sandbox.MayBeMissing() {
		t.Fatalf("%s: %v", raw, err)
	}
	UseFlag(&flag)
	defer UseFlag(nil)
	for _, files := range []bool{true, false} {
		if got := strings.Join(Limits(files, nil), "\n"); !strings.Contains(got, "requiredMaximumVersion in --settings has no effect") || strings.Contains(got, "spinner") ||
			strings.Contains(got, "deniedModels") != files {
			t.Errorf("%t: %s", files, got)
		}
	}
}
