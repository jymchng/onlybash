package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// strictPluginOnlyCustomization for hooks: those of the managed settings, of
// the administrator's files and of plugins run, no other.
func TestPluginOnlyHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", home)
	managed := filepath.Join(home, "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	const some = `{"Stop":[{"hooks":[{"type":"command","command":"echo hi"}]}]}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"hooks":`+some+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, locked := range []bool{false, true} {
		text := `{"hooks":` + some + `}`
		if locked {
			text = `{"strictPluginOnlyCustomization":["hooks"],"hooks":` + some + `}`
		}
		if err := os.WriteFile(managed, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		set := Load("", nil, &config.Settings{Hooks: json.RawMessage(some)})
		set.AddFiles([]FromFile{
			{Kind: KindSkill, Name: "own", Path: filepath.Join(home, "a.md"), Hooks: json.RawMessage(some)},
			{Kind: KindSkill, Name: "plugin", Path: filepath.Join(home, "b.md"), Hooks: json.RawMessage(some), Plugin: true},
			{Kind: KindSkill, Name: "admin", Path: filepath.Join(home, "c.md"), Hooks: json.RawMessage(some), Managed: true},
		})
		if len(set.Sources) != 6 {
			t.Fatalf("%+v", set.Sources)
		}
		for _, src := range set.Sources {
			stays := src.Scope == config.ScopeManaged || src.Name == "plugin"
			if off := src.Status == StatusDisabled; off != (locked && !stays) {
				t.Errorf("locked %v: %s %s is %s", locked, src.Scope, src.Name, src.Status)
			}
		}
	}
}
