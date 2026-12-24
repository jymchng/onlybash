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
