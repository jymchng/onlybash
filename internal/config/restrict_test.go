package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
)

func writeAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Whose lists count: what denies from every file, and what allows from the
// repository only when nobody else has a list.
func TestWhichServersMayStart(t *testing.T) {
	const servers = `"mcpServers":{"a":{"command":"run","args":["a"]},"b":{"url":"https://b.example/mcp"}}`
	for name, c := range map[string]struct{ user, shared, managed, blocked string }{
		"none":                         {},
		"denied by name":               {user: `,"deniedMcpServers":[{"serverName":"a"}]`, blocked: "a"},
		"denied by command":            {user: `,"deniedMcpServers":[{"serverCommand":["run","a"]}]`, blocked: "a"},
		"denied by address":            {user: `,"deniedMcpServers":[{"serverUrl":"https://*.example/*"}]`, blocked: "b"},
		"denied by the repository":     {shared: `{"deniedMcpServers":[{"serverName":"b"}]}`, blocked: "b"},
		"denied by the administrator":  {managed: `{"deniedMcpServers":[{"serverName":"b"}]}`, blocked: "b"},
		"an empty list":                {user: `,"allowedMcpServers":[]`, blocked: "a b"},
		"allowed":                      {user: `,"allowedMcpServers":[{"serverName":"a"}]`, blocked: "b"},
		"denied wins":                  {user: `,"allowedMcpServers":[{"serverName":"a"}],"deniedMcpServers":[{"serverName":"a"}]`, blocked: "a b"},
		"the repository narrows":       {shared: `{"allowedMcpServers":[{"serverName":"a"}]}`, blocked: "b"},
		"the repository cannot add":    {user: `,"allowedMcpServers":[{"serverName":"a"}]`, shared: `{"allowedMcpServers":[{"serverName":"b"}]}`, blocked: "b"},
		"the administrator's and mine": {user: `,"allowedMcpServers":[{"serverName":"a"}]`, managed: `{"allowedMcpServers":[{"serverName":"b"}]}`},
		"the administrator's alone":    {user: `,"allowedMcpServers":[{"serverName":"a"}]`, managed: `{"allowManagedMcpServersOnly":true,"allowedMcpServers":[{"serverName":"b"}]}`, blocked: "a"},
		"no list of the administrator": {user: `,"allowedMcpServers":[{"serverName":"a"}]`, managed: `{"allowManagedMcpServersOnly":true}`},
		"the administrator's server":   {managed: `{"allowedMcpServers":[],"mcpServers":{"a":{"command":"theirs"}}}`, blocked: "b"},
	} {
		dir := limitsHome(t, "{"+servers+c.user+"}", "", c.managed)
		if c.shared != "" {
			writeAt(t, filepath.Join(dir, ProjectDir, SettingsFile), c.shared)
		}
		list, err := MCPEntries(dir)
		if err != nil {
			t.Fatal(name, err)
		}
		var blocked []string
		for _, e := range list {
			if e.Blocked != "" {
				blocked = append(blocked, e.Name)
			}
		}
		slices.Sort(blocked)
		if got := strings.Join(blocked, " "); got != c.blocked {
			t.Errorf("%s: blocked %q, want %q", name, got, c.blocked)
		}
	}
	dir := limitsHome(t, `{}`, "", `{"deniedMcpServers":`)
	list := []mcp.Entry{{Name: "x", Config: mcp.ServerConfig{Command: "x"}}}
	if BlockMCP(dir, list); list[0].Blocked == "" {
		t.Error("a file that cannot be read lets servers start")
	}
}

func TestEffortCaps(t *testing.T) {
	for _, c := range []struct{ user, project, managed, id, want string }{
		{``, ``, ``, "m", ""},
		{`{"maxEffortLevel":"high"}`, ``, ``, "m", "high"},
		{`{"maxEffortLevel":"high"}`, `{"maxEffortLevel":"low"}`, ``, "m", "low"},
		{`{"maxEffortLevel":"max"}`, ``, `{"maxEffortLevel":"medium"}`, "m", "medium"},
		{`{"maxEffortLevel":"medium","modelSettings":{"claude-sonnet-4-6":{"maxEffortLevel":"max"}}}`, ``, ``, "claude-sonnet-4-6-20260101", ""},
		{`{"maxEffortLevel":"medium","modelSettings":{"claude-sonnet-4-6":{"maxEffortLevel":"max"}}}`, ``, `{"maxEffortLevel":"high"}`, "claude-sonnet-4-6", "high"},
		{`{"maxEffortLevel":"nonsense"}`, ``, ``, "m", ""},
	} {
		dir := limitsHome(t, c.user, c.project, c.managed)
		e, err := LoadEffort(nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, run := e.Cap(c.id), EffortCap(dir, nil)(c.id); got != c.want || run != c.want {
			t.Errorf("%+v: %q, in a run %q", c, got, run)
		}
	}
	for _, c := range [][4]string{
		{"m", "high", "low", "low"}, {"m", "low", "high", "low"}, {"m", "high", "", "high"}, {"m", "", "medium", "medium"}, {"m", "", "high", ""},
		{"claude-opus-5-5", "", "high", "high"}, {"claude-opus-5-5", "", "xhigh", ""},
	} {
		if got := CappedEffort(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: %q", c, got)
		}
	}
}

// allowManagedPermissionRulesOnly drops every other file's rules, from what a
// run gets and from what /permissions lists; the folder blocks hold from any.
func TestManagedRulesOnly(t *testing.T) {
	user, project := `{"permissions":{"allow":["Bash(a)"],"ask":["Bash(b)"],"deny":["Bash(c)"]}}`, `{"permissions":{"deny":["Bash(d)"],"blockReadsOutsideWorkingDirectories":true}}`
	rules := func(managed string) (string, *PermissionSettings, int) {
		dir := limitsHome(t, user, "", managed)
		writeAt(t, filepath.Join(dir, ProjectDir, SettingsFile), project)
		p, err := ReadTaskPermissions(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(slices.Concat(p.Allow, p.Ask, p.Deny), " "), p, len(PermissionRules(dir, nil))
	}
	got, p, n := rules(`{"permissions":{"allow":["Bash(m)"]}}`)
	if got != "Bash(a) Bash(m) Bash(b) Bash(c) Bash(d)" || n != 5 || p.ManagedRulesOnly || !p.BlockReads || p.BlockWrites {
		t.Errorf("without the key: %q, %d listed, %+v", got, n, p)
	}
	got, p, n = rules(`{"allowManagedPermissionRulesOnly":true,"permissions":{"allow":["Bash(m)"]}}`)
	if got != "Bash(m)" || n != 1 || !p.ManagedRulesOnly || !p.BlockReads {
		t.Errorf("with it: %q, %d listed, %+v", got, n, p)
	}
	if got, p, _ = rules(`{"allowManagedPermissionRulesOnly":true}`); got != "" || !p.ManagedRulesOnly {
		t.Errorf("without managed rules: %q %+v", got, p)
	}
}

func TestMarketplaceListsAreManaged(t *testing.T) {
	src := t.TempDir()
	writeAt(t, filepath.Join(src, ".claude-plugin", "marketplace.json"), `{"name":"team","plugins":[]}`)
	add := func(user, managed string) error {
		limitsHome(t, user, "", managed)
		_, err := PluginStore().AddMarketplace(t.Context(), src, "/")
		return err
	}
	if err := add(`{"strictKnownMarketplaces":[]}`, ``); err != nil {
		t.Errorf("a list of the person's: %v", err)
	}
	for _, managed := range []string{`{"strictKnownMarketplaces":[]}`, `{"allowedMarketplaces":[]}`, `{"blockedMarketplaces":[{"source":"pathPattern","pathPattern":"."}]}`, `{"broken`} {
		if add(``, managed) == nil {
			t.Errorf("%s: added", managed)
		}
	}
}
