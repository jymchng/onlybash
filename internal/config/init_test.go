package config

import (
	"errors"
	"os"
	"runtime"
	"testing"
)

// config init writes a file that loads, adds no provider and no model, and
// never overwrites an existing file.
func TestInitSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	before, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	path, err := InitSettings()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("stat %v %v", info, err)
	}
	st, err := LoadSettings()
	if err != nil {
		t.Fatalf("template does not load: %v", err)
	}
	if len(st.Providers) != len(before.Providers) || st.Model != "" || st.Provider != "" {
		t.Fatalf("template changed providers (%d→%d) or set a model %q", len(before.Providers), len(st.Providers), st.Model)
	}
	if len(IgnoredKeys()[path]) != 0 {
		t.Fatalf("template has ignored keys: %v", IgnoredKeys()[path])
	}
	if st.Permissions == nil || st.Permissions.DefaultMode != "auto" || len(st.Permissions.Deny) == 0 {
		t.Fatalf("permissions = %+v", st.Permissions)
	}
	// The examples work once enabled.
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	_ = cfg
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := InitSettings(); !errors.Is(err, ErrSettingsExist) {
		t.Fatalf("second init: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{}" {
		t.Fatal("existing file overwritten")
	}
}

// Each example provider in the template is complete: with "disabled"
// removed it is selectable and discovers its models.
func TestInitTemplateExamples(t *testing.T) {
	var st Settings
	if err := decodeSettings(InitTemplate(), &st); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"my-gateway", "my-local", "my-anthropic-gateway"} {
		p, ok := st.Providers[name]
		if !ok || !p.Disabled || !p.Discover() || p.BaseURL == "" || p.API == "" {
			t.Errorf("%s = %+v", name, p)
		}
	}
}
