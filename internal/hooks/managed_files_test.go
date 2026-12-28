package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Card #466: the hooks in a skill or agent file of the administrator run
// without an approval, and only the managed settings switch them off.
func TestManagedFileHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", home)
	managed := filepath.Join(home, "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	file := FromFile{Kind: KindSkill, Name: "deploy", Path: filepath.Join(home, "SKILL.md"), Managed: true,
		Hooks: json.RawMessage(`{"Stop":[{"hooks":[{"type":"command","command":"echo hi"}]}]}`)}
	for _, c := range []struct {
		managed, own string
		want         Status
	}{
		{"{}", "{}", StatusApproved},
		{"{}", `{"disableAllHooks":true}`, StatusApproved},
		{`{"allowManagedHooksOnly":true}`, "{}", StatusApproved},
		{`{"disableAllHooks":true}`, "{}", StatusDisabled},
	} {
		for p, text := range map[string]string{managed: c.managed, filepath.Join(home, "settings.json"): c.own} {
			if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		set := Load("", []string{"none"})
		set.AddFiles([]FromFile{file})
		src := set.Skill("deploy")
		if src == nil || src.Status != c.want || src.Pending() {
			t.Errorf("%+v: %+v", c, src)
		}
	}
	file.Managed = false
	set := Load("", nil)
	set.AddFiles([]FromFile{file})
	if src := set.Skill("deploy"); src == nil || src.Status == StatusApproved {
		t.Errorf("a person's: %+v", src)
	}
}
