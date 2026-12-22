package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectMemorySettingsAndScopes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "")

	project := t.TempDir()
	sub := filepath.Join(project, "src")
	for _, dir := range []string{sub, filepath.Join(project, ".git")} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(project, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, notes, err := ProjectMemory(sub)
	project, _ = filepath.EvalSymlinks(project) // files are named by their real path
	sub, _ = filepath.EvalSymlinks(sub)
	if err != nil || notes == nil {
		t.Fatalf("ProjectMemory: notes=%v err=%v", notes, err)
	}
	want := map[string]bool{
		filepath.Join(home, "ONLYBASH.md"):  false,
		filepath.Join(project, "AGENTS.md"): false,
		filepath.Join(sub, "CLAUDE.md"):     false,
	}
	for _, f := range files {
		if _, ok := want[f.Path()]; ok {
			want[f.Path()] = true
		}
	}
	for path, found := range want {
		if !found {
			t.Errorf("missing candidate %s", path)
		}
	}
	_, rootNotes, err := ProjectMemory(project)
	if err != nil || rootNotes == nil || rootNotes.Dir != notes.Dir {
		t.Fatalf("root and subdirectory use different notes: %v, %v", rootNotes, err)
	}
	_, other, err := ProjectMemory(t.TempDir())
	if err != nil || other == nil || other.Dir == notes.Dir {
		t.Fatalf("independent projects share notes: %v, %v", other, err)
	}
	if err := SetProjectAutoMemory(sub, false); err != nil {
		t.Fatal(err)
	}
	if _, notes, err := ProjectMemory(sub); err != nil || notes != nil {
		t.Fatalf("toggle failed: %v, %v", notes, err)
	}
	if err := SetProjectAutoMemory(sub, true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "1")
	if _, notes, err := ProjectMemory(sub); err != nil || notes != nil {
		t.Fatalf("environment override failed: %v, %v", notes, err)
	}
}
