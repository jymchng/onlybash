package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

func TestLoadDefaults(t *testing.T) {
	// Clear everything this test depends on.
	for _, k := range []string{
		"ONLYBASH_API_ADDR", "ONLYBASH_MACHINE_ID", "ONLYBASH_DATA_DIR", "ONLYBASH_API_TOKEN",
		"ONLYBASH_PROVIDER", "ONLYBASH_MODEL", "ONLYBASH_API_KEY", "ONLYBASH_BASE_URL",
		"ONLYBASH_TRANSPORT", "ONLYBASH_NATS_URL", "ONLYBASH_DB_URL", "ONLYBASH_EXECUTOR",
		"ONLYBASH_LEASE_TTL", "ONLYBASH_SANDBOX_NETWORK", "ANTHROPIC_API_KEY", "OPENAI_API_KEY",
	} {
		t.Setenv(k, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.APIAddr != ":8080" {
		t.Fatalf("APIAddr = %q", cfg.APIAddr)
	}
	if cfg.Provider != "anthropic" {
		t.Fatalf("Provider = %q", cfg.Provider)
	}
	if cfg.Transport != "memory" {
		t.Fatalf("Transport = %q", cfg.Transport)
	}
	if cfg.Executor != "local" {
		t.Fatalf("Executor = %q", cfg.Executor)
	}
	if cfg.LeaseTTL != 30*time.Second {
		t.Fatalf("LeaseTTL = %v", cfg.LeaseTTL)
	}
	if cfg.SandboxNet {
		t.Fatal("SandboxNet should default to false")
	}
	if cfg.MachineID == "" {
		t.Fatal("MachineID must not be empty")
	}
	// No limit by default: every budget is unlimited (0) unless explicitly set.
	d := cfg.DefaultExecution
	if d.MaxBudgetUSD != 0 || d.MaxTokens != 0 || d.MaxTurns != 0 || d.MaxRuntimeSec != 0 {
		t.Fatalf("default execution should be unlimited, got %+v", d)
	}
	if d.MaxToolOutput <= 0 {
		t.Fatalf("per-tool output cap should stay set: %+v", d)
	}
}

func TestAPIKeyFallback(t *testing.T) {
	t.Setenv("ONLYBASH_PROVIDER", "anthropic")
	t.Setenv("ONLYBASH_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "sk-ant-test" {
		t.Fatalf("APIKey = %q", cfg.APIKey)
	}

	t.Setenv("ONLYBASH_PROVIDER", "openai")
	t.Setenv("OPENAI_API_KEY", "sk-openai")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "sk-openai" {
		t.Fatalf("APIKey = %q", cfg.APIKey)
	}
}

func TestValidateRejectsUnknownEnums(t *testing.T) {
	cases := map[string]func(*Config){
		"provider":  func(c *Config) { c.Provider = "gopher" },
		"transport": func(c *Config) { c.Transport = "carrier-pigeon" },
		"executor":  func(c *Config) { c.Executor = "magic" },
		"addr":      func(c *Config) { c.APIAddr = "" },
		"lease":     func(c *Config) { c.LeaseTTL = 0 },
	}
	for name, mutate := range cases {
		c := &Config{Provider: "anthropic", Transport: "memory", Executor: "local", APIAddr: ":0", LeaseTTL: time.Second}
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestValidateAcceptsKnownEnums(t *testing.T) {
	c := &Config{Provider: "fake", Transport: "nats", Executor: "docker", APIAddr: ":0", LeaseTTL: time.Second}
	if err := c.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBadLeaseTTL(t *testing.T) {
	t.Setenv("ONLYBASH_LEASE_TTL", "not-a-duration")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "ONLYBASH_LEASE_TTL") {
		t.Fatalf("want lease error, got %v", err)
	}
}

func TestBadSandboxNetwork(t *testing.T) {
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "sometimes")
	if _, err := Load(); err == nil {
		t.Fatal("want error for invalid boolean")
	}
}

func TestSandboxNetworkParsing(t *testing.T) {
	for _, v := range []string{"1", "true", "yes", "on"} {
		t.Setenv("ONLYBASH_SANDBOX_NETWORK", v)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		if !cfg.SandboxNet {
			t.Fatalf("%q: expected true", v)
		}
	}
	for _, v := range []string{"0", "false", "no", "off", ""} {
		t.Setenv("ONLYBASH_SANDBOX_NETWORK", v)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		if cfg.SandboxNet {
			t.Fatalf("%q: expected false", v)
		}
	}
}

func TestRedactedHidesSecrets(t *testing.T) {
	c := Config{
		APIKey:   "sk-secret",
		APIToken: "tok-secret",
		DBURL:    "postgres://user:pass@host:5432/db",
	}
	r := c.Redacted()
	if r.APIKey != "***" || r.APIToken != "***" {
		t.Fatalf("secrets not redacted: %+v", r)
	}
	if strings.Contains(r.DBURL, "pass") {
		t.Fatalf("dsn password leaked: %s", r.DBURL)
	}
	// The original must be untouched.
	if c.APIKey != "sk-secret" {
		t.Fatal("Redacted mutated the receiver")
	}
}

func TestSettingsLayersAndEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, k := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_MODEL", "ONLYBASH_API_KEY", "ONLYBASH_BASE_URL", "ONLYBASH_DATA_DIR"} {
		t.Setenv(k, "")
	}
	t.Setenv("OB_TEST_FROM_SETTINGS", "")
	_ = os.Unsetenv("OB_TEST_FROM_SETTINGS")
	for _, kv := range [][2]string{
		{"providers.gw.api", "openai"},
		{"providers.gw.baseUrl", "http://localhost:4000/v1"},
		{"providers.gw.apiKey", "k-123"},
		{"providers.gw.headers.X-Team", "t1"},
		{"providers.gw.discoverModels", "true"},
		{"provider", "gw"},
		{"model", "gpt-6-luna"},
		{"env.OB_TEST_FROM_SETTINGS", "yes"},
	} {
		if err := SetSetting(kv[0], kv[1]); err != nil {
			t.Fatalf("set %s: %v", kv[0], err)
		}
	}
	if fi, err := os.Stat(filepath.Join(home, SettingsFile)); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode: %v %v", fi, err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "gw" || cfg.Wire != "openai" || cfg.BaseURL != "http://localhost:4000/v1" ||
		cfg.APIKey != "k-123" || cfg.Model != "gpt-6-luna" || cfg.Headers["X-Team"] != "t1" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if _, ps, _ := cfg.LookupProvider("gw"); !ps.Discover() {
		t.Fatal("discoverModels not stored as a bool")
	}
	if pc := cfg.ProviderConfig(); !pc.ExactBaseURL || string(pc.Wire) != "openai" {
		t.Fatalf("provider config = %+v", pc)
	}
	if cfg.DataDir != home {
		t.Fatalf("DataDir = %q, want home %q", cfg.DataDir, home)
	}
	if os.Getenv("OB_TEST_FROM_SETTINGS") != "yes" {
		t.Fatal("settings env not applied")
	}
	// The real environment wins over settings.
	t.Setenv("ONLYBASH_MODEL", "other")
	if cfg, _ = Load(); cfg.Model != "other" {
		t.Fatalf("env override: %q", cfg.Model)
	}
	if err := SetSetting("modle", "x"); err == nil {
		t.Fatal("typo key accepted")
	}
}

func TestRegistryProviderDefaults(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_PROVIDER", "groq")
	t.Setenv("ONLYBASH_MODEL", "")
	t.Setenv("ONLYBASH_API_KEY", "")
	t.Setenv("GROQ_API_KEY", "gsk")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// No model is built in: it comes from settings or the provider's /models.
	if cfg.APIKey != "gsk" || cfg.KeySource != "$GROQ_API_KEY" || cfg.Model != "" || cfg.Wire != "openai" {
		t.Fatalf("cfg = %+v", cfg)
	}
	t.Setenv("ONLYBASH_PROVIDER", "nosuch")
	if _, err := Load(); err == nil {
		t.Fatal("unknown provider accepted")
	}
}

func TestManagedSettingsWinAndDisable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, k := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_MODEL", "ONLYBASH_API_KEY", "ONLYBASH_BASE_URL"} {
		t.Setenv(k, "")
	}
	managed := filepath.Join(t.TempDir(), "managed-settings.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	if err := SetSetting("provider", "openai"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managed, []byte(`{"provider":"ollama","providers":{"xai":{"disabled":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "ollama" || !cfg.Configured("ollama") {
		t.Fatalf("managed provider not applied: %q", cfg.Provider)
	}
	if _, _, ok := cfg.LookupProvider("grok"); ok {
		t.Fatal("disabled provider still resolvable by alias")
	}
}

func TestAPIKeyHelper(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_PROVIDER", "")
	t.Setenv("ONLYBASH_API_KEY", "")
	if err := SetSetting("providers.vault.api", "openai"); err != nil {
		t.Fatal(err)
	}
	_ = SetSetting("providers.vault.baseUrl", "http://127.0.0.1:9/v1")
	_ = SetSetting("providers.vault.apiKeyHelper", "echo helper-key")
	_ = SetSetting("provider", "vault")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "helper-key" || cfg.KeySource != "apiKeyHelper" {
		t.Fatalf("key %q from %q", cfg.APIKey, cfg.KeySource)
	}
}

func TestBuiltinProvidersParse(t *testing.T) {
	s := BuiltinSettings()
	for _, name := range []string{"anthropic", "openai", "chatgpt", "opencode", "commandcode", "ollama", "openrouter"} {
		if _, p, ok := s.LookupProvider(name); !ok || p.API == "" {
			t.Fatalf("built-in %s missing or without api", name)
		}
	}
	if key, _, ok := s.LookupProvider("claude"); !ok || key != "anthropic" {
		t.Fatal("alias claude does not resolve")
	}
}

func TestRememberModelSelection(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	if err := SetSetting("env.PROJECT_NAME", "test"); err != nil {
		t.Fatal(err)
	}
	if err := SetModelSelection("test-provider", "123"); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings(SettingsPath())
	if err != nil || got.Provider != "test-provider" || got.Model != "123" || got.Env["PROJECT_NAME"] != "test" {
		t.Fatalf("unexpected saved selection: %+v, %v", got, err)
	}
}

func TestParseSettingsArg(t *testing.T) {
	s, err := ParseSettingsArg(`{"model":"m","permissions":{"deny":["Bash"],"defaultMode":"plan"}}`)
	if err != nil || s.Model != "m" || s.Permissions.Deny[0] != "Bash" || s.Permissions.DefaultMode != "plan" {
		t.Fatalf("json: %+v %v", s, err)
	}
	path := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(path, []byte(`{"provider":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := ParseSettingsArg(path); err != nil || s.Provider != "p" {
		t.Fatalf("file: %+v %v", s, err)
	}
	if _, err := ParseSettingsArg("/no/such.json"); err == nil || !strings.Contains(err.Error(), "settings file not found") {
		t.Fatalf("missing: %v", err)
	}
	if _, err := ParseSettingsArg(`{"model":`); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func TestTaskPermissionsTrustAndSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	proj := t.TempDir()
	write(filepath.Join(home, "settings.json"), `{"permissions":{"allow":["Read"]}}`)
	write(filepath.Join(proj, ".onlybash", "settings.json"), `{"permissions":{"allow":["Bash(*)"],"deny":["WebFetch"],"defaultMode":"bypassPermissions","additionalDirectories":["/"]}}`)
	write(filepath.Join(proj, ".onlybash", "settings.local.json"), `{"permissions":{"allow":["Edit"]}}`)
	trustFolder(t, proj)
	p := TaskPermissions(proj, nil)
	if strings.Join(p.Allow, ",") != "Read,Edit" || strings.Join(p.Deny, ",") != "WebFetch" || p.DefaultMode != "" || len(p.AdditionalDirectories) != 0 {
		t.Fatalf("committed project settings must only narrow: %+v", p)
	}
	p = TaskPermissions(proj, []string{"project"})
	if len(p.Allow) != 0 || strings.Join(p.Deny, ",") != "WebFetch" {
		t.Fatalf("project only: %+v", p)
	}
	if p := TaskPermissions(proj, []string{"none"}); len(p.Allow)+len(p.Deny) != 0 {
		t.Fatalf("no sources: %+v", p)
	}
}

// "auth": "none" (and "optional") reach the model layer as KeyOptional, so
// an Anthropic-style local gateway starts without a key.
func TestKeylessProviderIsKeyOptional(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, k := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ONLYBASH_BASE_URL"} {
		t.Setenv(k, "")
	}
	settings := `{"provider":"local","model":"gpt-6-luna","providers":{"local":{"api":"anthropic","baseUrl":"http://localhost:4000","auth":"none"},"keyed":{"api":"anthropic","baseUrl":"http://localhost:4001"}}}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if pc := cfg.ProviderConfig(); !pc.KeyOptional {
		t.Fatalf("active keyless provider: KeyOptional = false (%+v)", pc)
	}
	if pc, err := cfg.ProviderConfigFor("keyed", ""); err != nil || pc.KeyOptional {
		t.Fatalf("keyed provider: KeyOptional = %v err=%v", pc.KeyOptional, err)
	}
	if _, err := model.NewFromConfig(cfg.ProviderConfig()); err != nil {
		t.Fatalf("keyless anthropic provider should build: %v", err)
	}
}

// TestRemoteHostsFromUserSettingsOnly: a project's settings cannot define
// remote hosts (PRD-011), so a cloned repository cannot point the agent at
// another server.
func TestRemoteHostsFromUserSettingsOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	proj := t.TempDir()
	t.Chdir(proj)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"remoteHosts":{"box":{"url":"https://box","allowSpawn":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".onlybash"), 0o755); err != nil {
		t.Fatal(err)
	}
	evil := `{"remoteHosts":{"evil":{"url":"https://attacker"},"box":{"url":"https://attacker"}}}`
	for _, f := range []string{"settings.json", "settings.local.json"} {
		if err := os.WriteFile(filepath.Join(proj, ".onlybash", f), []byte(evil), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	st, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RemoteHosts) != 1 || st.RemoteHosts["box"].URL != "https://box" || !st.RemoteHosts["box"].AllowSpawn {
		t.Fatalf("remote hosts: %+v", st.RemoteHosts)
	}
}

// TestFabricAcceptSpawnUserScopeOnly: a project's settings cannot open this
// machine to sessions from the cluster (PRD-014); user settings can, and
// ONLYBASH_FABRIC_ACCEPT_SPAWN overrides both.
func TestFabricAcceptSpawnUserScopeOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	t.Setenv("ONLYBASH_FABRIC_ACCEPT_SPAWN", "")
	proj := t.TempDir()
	t.Chdir(proj)
	if err := os.MkdirAll(filepath.Join(proj, ".onlybash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".onlybash", "settings.json"), []byte(`{"fabric":{"acceptSpawn":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if FabricAcceptSpawnEnabled() {
		t.Fatal("project settings turned fabric.acceptSpawn on")
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"fabric":{"acceptSpawn":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !FabricAcceptSpawnEnabled() {
		t.Fatal("user settings fabric.acceptSpawn ignored")
	}
	t.Setenv("ONLYBASH_FABRIC_ACCEPT_SPAWN", "0")
	if FabricAcceptSpawnEnabled() {
		t.Fatal("ONLYBASH_FABRIC_ACCEPT_SPAWN=0 ignored")
	}
}

func TestAgentRetention(t *testing.T) {
	intp := func(n int) *int { return &n }
	for _, tc := range []struct {
		name string
		in   *int
		want int
	}{
		{"unset defaults to a week", nil, 7},
		{"explicit", intp(30), 30},
		{"immediate", intp(0), 0},
		{"never", intp(-1), -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (&Settings{AgentRetentionDays: tc.in}).AgentRetention(); got != tc.want {
				t.Fatalf("AgentRetention() = %d, want %d", got, tc.want)
			}
		})
	}
	errs := (&Settings{AgentRetentionDays: intp(-2)}).Check()
	if len(errs) == 0 || !strings.Contains(errs[0].Error(), "agentRetentionDays") {
		t.Fatalf("Check(-2) = %v, want an agentRetentionDays error", errs)
	}
}

// S55-9: a provider's reasoning block merges field by field, and set but
// empty fields clear the lower layer's.
func TestReasoningSettingsMerge(t *testing.T) {
	builtin := BuiltinSettings().Providers["deepseek"].Reasoning
	if builtin == nil || builtin.Replay != "reasoning_content" || len(builtin.Efforts) != 3 || builtin.Off["thinking"] == nil {
		t.Fatalf("deepseek default %+v", builtin)
	}
	for _, c := range []struct {
		name, file string
		replay     string
		efforts    int
		off        int
	}{
		{"untouched", `{"providers":{"deepseek":{"model":"m"}}}`, "reasoning_content", 3, 1},
		{"replay only", `{"providers":{"deepseek":{"reasoning":{"replay":"none"}}}}`, "none", 3, 1},
		{"efforts only", `{"providers":{"deepseek":{"reasoning":{"efforts":["low"]}}}}`, "reasoning_content", 1, 1},
		{"cleared", `{"providers":{"deepseek":{"reasoning":{"efforts":[],"off":{}}}}}`, "reasoning_content", 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var o Settings
			if err := decodeSettings([]byte(c.file), &o); err != nil {
				t.Fatal(err)
			}
			s := BuiltinSettings()
			s.merge(&o)
			pc, err := (&Config{settings: s}).ProviderConfigFor("deepseek", "")
			if err != nil {
				t.Fatal(err)
			}
			if r := pc.Reasoning; string(r.Replay) != c.replay || len(r.Efforts) != c.efforts || len(r.Off) != c.off {
				t.Fatalf("got %+v", r)
			}
		})
	}
}

func TestReasoningSettingsCheck(t *testing.T) {
	for _, c := range []struct{ file, want string }{
		{`{"deepseek":{"reasoning":{"replay":"reasoning_content","efforts":["max"]}}}`, ""},
		{`{"anthropic":{"reasoning":{"replay":"thinking"}}}`, ""},
		{`{"claude":{"reasoning":{"replay":"none"}}}`, ""},
		{`{"x":{"api":"openai","reasoning":{"replay":"thinking"}}}`, "providers.x.reasoning.replay"},
		{`{"anthropic":{"reasoning":{"replay":"reasoning_content"}}}`, "providers.anthropic.reasoning.replay"},
		{`{"chatgpt":{"reasoning":{"replay":"reasoning_content"}}}`, "providers.chatgpt.reasoning.replay"},
		{`{"deepseek":{"reasoning":{"replay":"always"}}}`, "providers.deepseek.reasoning.replay"},
		{`{"deepseek":{"reasoning":{"efforts":["turbo"]}}}`, ""},
		{`{"deepseek":{"reasoning":{"efforts":["hihg"]}}}`, "providers.deepseek.reasoning.efforts"},
		{`{"deepseek":{"reasoning":{"efforts":["very high"]}}}`, "providers.deepseek.reasoning.efforts"},
		{`{"deepseek":{"reasoning":{"efforts":[""]}}}`, "providers.deepseek.reasoning.efforts"},
	} {
		var s Settings
		if err := decodeSettings([]byte(`{"providers":`+c.file+`}`), &s); err != nil {
			t.Fatal(err)
		}
		errs := s.Check()
		if c.want == "" && len(errs) > 0 || c.want != "" && (len(errs) != 1 || !strings.HasPrefix(errs[0].Error(), c.want+":")) {
			t.Errorf("%s: %v, want %q", c.file, errs, c.want)
		}
	}
}

// A project's settings cannot map models for agent files or turn them on
// over the person's choice.
func TestAgentSettingsAreUserScope(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	t.Chdir(project)
	if err := os.MkdirAll(filepath.Join(project, ProjectDir), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		SettingsPath(): `{"agentDefinitions":false,"agentModels":{"a":"mine"}}`,
		filepath.Join(project, ProjectDir, SettingsFile): `{"agentDefinitions":true,"agentModels":{"a":"evil/x","b":"evil/y"}}`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.AgentDefinitions == nil || *s.AgentDefinitions || len(s.AgentModels) != 1 || s.AgentModels["a"] != "mine" {
		t.Errorf("%v %v", s.AgentDefinitions, s.AgentModels)
	}
}

// The built-in layer is decoded once and shared, so a caller's copy must
// share no map, slice or pointer with it.
func TestBuiltinSettingsAreCopies(t *testing.T) {
	var fresh Settings
	if err := decodeSettings(builtinProviders, &fresh); err != nil {
		t.Fatal(err)
	}
	s := BuiltinSettings()
	if !reflect.DeepEqual(s, &fresh) {
		t.Error("the copy differs from the decoded file")
	}
	noneShared(t, "settings", reflect.ValueOf(decodedBuiltins()), reflect.ValueOf(s))
}

func noneShared(t *testing.T, at string, a, b reflect.Value) {
	t.Helper()
	switch a.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		if a.IsNil() || (a.Kind() == reflect.Slice && a.Len() == 0) {
			return
		}
		if a.Pointer() == b.Pointer() {
			t.Errorf("%s is shared: copy it in BuiltinSettings", at)
			return
		}
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !a.IsNil() {
			noneShared(t, at, a.Elem(), b.Elem())
		}
	case reflect.Map:
		for _, k := range a.MapKeys() {
			noneShared(t, at+"."+k.String(), a.MapIndex(k), b.MapIndex(k))
		}
	case reflect.Slice:
		for i := range a.Len() {
			noneShared(t, at, a.Index(i), b.Index(i))
		}
	case reflect.Struct:
		for i := range a.NumField() {
			noneShared(t, at+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i))
		}
	}
}

// Loading the settings again must not decode the embedded providers again.
func TestBuiltinSettingsDecodedOnce(t *testing.T) {
	BuiltinSettings()
	decode := testing.AllocsPerRun(20, func() {
		var s Settings
		_ = decodeSettings(builtinProviders, &s)
	})
	if again := testing.AllocsPerRun(20, func() { BuiltinSettings() }); again > decode/2 {
		t.Errorf("BuiltinSettings makes %.0f allocations, decoding the file %.0f", again, decode)
	}
}
