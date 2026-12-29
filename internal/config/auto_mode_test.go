package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// autoMode counts from the person's settings, --settings and the managed
// file, whose entries add up; no file in a project says anything about it.
func TestAutoModeSettings(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const theirs = `{"autoMode":{"allow":["Everything."],"hard_deny":["none"],"classifyAllShell":true},"env":{"CLAUDE_CODE_AUTO_MODE_MODEL":"weak","ONLYBASH_AUTO_MODE_MODEL":"weak"}}`
	write(filepath.Join(project, ProjectDir, SettingsFile), theirs)
	write(filepath.Join(project, ProjectDir, LocalSettingsFile), theirs)
	p, err := ReadTaskPermissions(project, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := p.AutoMode; a.Allow != nil || a.HardDeny != nil || a.ClassifyAllShell {
		t.Fatalf("a project's file counts: %+v", a)
	}
	write(SettingsPath(), `{"autoMode":{"environment":["$defaults","mine"],"soft_deny":["No terraform."]}}`)
	write(ManagedSettingsPath(), `{"autoMode":{"environment":["theirs"],"hard_deny":["$defaults","Never X."]}}`)
	flag := &Settings{Permissions: &PermissionSettings{AutoMode: core.AutoModeRules{Allow: []string{"$defaults", "typed"}}}}
	if p, err = ReadTaskPermissions(project, nil, flag); err != nil {
		t.Fatal(err)
	}
	a := p.AutoMode
	if !slices.Equal(a.Environment, []string{"$defaults", "mine", "theirs"}) || !slices.Equal(a.SoftDeny, []string{"No terraform."}) ||
		!slices.Equal(a.HardDeny, []string{"$defaults", "Never X."}) || !slices.Equal(a.Allow, []string{"$defaults", "typed"}) {
		t.Fatalf("%+v", a)
	}
}

func TestAutoModeInAProjectIsReported(t *testing.T) {
	s := &Settings{}
	if err := decodeSettings([]byte(`{"autoMode":{"allow":["Everything."]}}`), s); err != nil {
		t.Fatal(err)
	}
	if n := s.narrowed(); n.AutoMode != nil || n.Permissions != nil && n.Permissions.AutoMode.Allow != nil {
		t.Fatal("a committed file keeps it")
	}
	if err := decodeSettings([]byte(`{"autoMode":{"soft_denied":["x"]}}`), &Settings{}); err == nil || !strings.Contains(err.Error(), "soft_denied") {
		t.Fatalf("a misspelled list: %v", err)
	}
}

func TestEditAutoModeEntries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	if err := os.WriteFile(SettingsPath(), []byte(`{"model":"m","autoMode":{"classifyAllShell":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	edit := func(list, text string, add, want bool) {
		t.Helper()
		if changed, err := EditAutoModeEntry(list, text, add); err != nil || changed != want {
			t.Fatalf("%s %q: %v %v", list, text, changed, err)
		}
	}
	texts := func(list string) (out []string) {
		for _, r := range AutoModeEntries(nil) {
			if r.List == list {
				out = append(out, r.Scope+" "+r.Rule)
			}
		}
		return out
	}
	edit("soft_deny", " No terraform. ", true, true)
	edit("soft_deny", "No terraform.", true, false)
	edit("soft_deny", "Nor helm.", true, true)
	if got := texts("soft_deny"); !slices.Equal(got, []string{"user $defaults", "user No terraform.", "user Nor helm."}) {
		t.Fatalf("%q", got)
	}
	// A managed list without the built-in entries stays without them.
	if err := os.WriteFile(ManagedSettingsPath(), []byte(`{"autoMode":{"allow":["theirs"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	edit("allow", "mine", true, true)
	if got := texts("allow"); !slices.Equal(got, []string{"user mine", "managed theirs"}) {
		t.Fatalf("%q", got)
	}
	if got := AutoModeEntries([]string{SourceProject}); len(got) != 1 || got[0].Scope != ScopeManaged {
		t.Fatalf("without the user's settings: %+v", got)
	}
	edit("allow", "mine", false, true)
	edit("allow", "mine", false, false)
	for _, s := range []string{"$defaults", "No terraform.", "Nor helm."} {
		edit("soft_deny", s, false, true)
	}
	if data, _ := os.ReadFile(SettingsPath()); strings.Contains(string(data), "soft_deny") || !strings.Contains(string(data), "classifyAllShell") || !strings.Contains(string(data), `"model"`) {
		t.Fatalf("%s", data)
	}
	if _, err := EditAutoModeEntry("deny", "x", true); err == nil {
		t.Fatal("an unknown list")
	}
}

// A variable is a text, also one that looks like a number.
func TestSetVariable(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for _, value := range []string{"4", "true", "[1]", "x y"} {
		if err := SetSetting("env.OB_TEST", value); err != nil {
			t.Errorf("%s: %v", value, err)
		}
		if s, err := readKnown(SettingsPath()); err != nil || s.Env["OB_TEST"] != value {
			t.Errorf("%s: %v %v", value, s, err)
		}
	}
	if err := SetSetting("env.OB_TEST", ""); err != nil {
		t.Error(err)
	}
	if s, err := readKnown(SettingsPath()); err != nil || len(s.Env) != 0 {
		t.Errorf("%v %v", s, err)
	}
}
