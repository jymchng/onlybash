package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A settings.json written for Claude Code loads unchanged: its keys either
// work (aliases, permissions, apiKeyHelper …) or are recorded as ignored.
func TestClaudeCodeSettingsFileLoads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	cc := `{
	  "$schema": "https://json.schemastore.org/claude-code-settings.json",
	  "model": "my-model",
	  "env": {"FOO_FROM_SETTINGS": "1"},
	  "apiKeyHelper": "echo k",
	  "permissions": {"allow": ["Bash(npm run test:*)"], "deny": ["Read(./.env)"], "defaultMode": "default"},
	  "autoCompactEnabled": false,
	  "promptCacheTtl": "1h",
	  "availableModels": ["my-*"],
	  "hooks": {"PreToolUse": []},
	  "statusLine": {"type": "command", "command": "x"},
	  "theme": "dark",
	  "cleanupPeriodDays": 30,
	  "includeCoAuthoredBy": false,
	  "wheelScrollAccelerationEnabled": false
	}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(cc), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.Model != "my-model" || st.APIKeyHelper != "echo k" || st.PromptCacheTTL != "1h" ||
		st.AutoCompact == nil || *st.AutoCompact || len(st.AvailableModels) != 1 ||
		st.Permissions == nil || st.Permissions.DefaultMode != "default" || len(st.Permissions.Deny) != 1 {
		t.Fatalf("settings = %+v perms %+v", st, st.Permissions)
	}
	if st.Theme != "dark" || st.StatusLine == nil || st.StatusLine.Command != "x" {
		t.Fatalf("theme %q statusLine %+v", st.Theme, st.StatusLine)
	}
	ign := IgnoredKeys()[filepath.Join(home, "settings.json")]
	if strings.Join(ign, ",") != "wheelScrollAccelerationEnabled" {
		t.Fatalf("ignored = %v", ign)
	}
	// A typo is still an error.
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modle":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(); err == nil {
		t.Fatal("typo accepted")
	}
}

// Claude Code's ANTHROPIC_* variables configure the anthropic provider.
func TestAnthropicEnvLayer(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("ONLYBASH_PROVIDER", "")
	t.Setenv("ANTHROPIC_BASE_URL", "https://gw.example")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "tok")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Team: core\nX-Env: dev")
	t.Setenv("ANTHROPIC_BETAS", "b1,b2")
	t.Setenv("ANTHROPIC_MODEL", "gw-model")
	t.Setenv("ONLYBASH_ENABLE_GATEWAY_MODEL_DISCOVERY", "1")
	st, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	a := st.Providers["anthropic"]
	if a.BaseURL != "https://gw.example" || a.APIKey != "Bearer tok" || a.AuthHeader != "Authorization" ||
		a.Headers["X-Team"] != "core" || a.Headers["X-Env"] != "dev" || a.Headers["anthropic-beta"] != "b1,b2" ||
		st.Model != "gw-model" || !a.Discover() {
		t.Fatalf("anthropic = %+v model %q", a, st.Model)
	}
}

// ONLYBASH_CONFIG_DIR is Claude Code's CLAUDE_CONFIG_DIR.
func TestConfigDirAlias(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", "")
	t.Setenv("ONLYBASH_CONFIG_DIR", "/tmp/obcfg")
	if Home() != "/tmp/obcfg" {
		t.Fatalf("home = %s", Home())
	}
}
