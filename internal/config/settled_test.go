package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TaskPermissions is ReadTaskPermissions for tests whose files are valid.
func TaskPermissions(projectDir string, sources []string) *PermissionSettings {
	p, err := ReadTaskPermissions(projectDir, sources)
	if err != nil {
		panic(err)
	}
	return p
}

func settledFiles(t *testing.T) (project string, paths map[string]string) {
	t.Helper()
	home, project, etc := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(etc, ManagedFile))
	if err := os.Mkdir(filepath.Join(project, ProjectDir), 0o755); err != nil {
		t.Fatal(err)
	}
	return project, map[string]string{
		SourceUser: SettingsPath(), SourceProject: filepath.Join(project, ProjectDir, SettingsFile),
		SourceLocal: filepath.Join(project, ProjectDir, LocalSettingsFile), "managed": ManagedSettingsPath(),
	}
}

func save(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Error(err)
	}
}

const denyLs = `{"permissions":{"deny":["Bash(ls)"]}}`

// A file that cannot be read is an error that names it; a missing one is
// not, nor is one from a source that is not used.
func TestUnreadableSettingsAreNamed(t *testing.T) {
	for _, scope := range []string{SourceUser, SourceProject, SourceLocal, "managed"} {
		for name, data := range map[string]string{
			"syntax": denyLs + "}", "cut short": denyLs[:20], "empty": "", "wrong type": `{"permissions":{"deny":"Bash(ls)"}}`,
			"folder": "", "link": "",
		} {
			project, paths := settledFiles(t)
			path := paths[scope]
			switch name {
			case "folder":
				if err := os.Mkdir(path, 0o755); err != nil {
					t.Fatal(err)
				}
			case "link":
				if err := os.Symlink(filepath.Join(project, "nowhere"), path); err != nil {
					t.Skip(err)
				}
			default:
				save(t, path, data)
			}
			if _, err := ReadTaskPermissions(project, nil); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("%s, %s: %v", scope, name, err)
			}
			if err := CheckTaskPermissions(project, nil); err == nil {
				t.Errorf("%s, %s: a single look finds nothing", scope, name)
			}
			if _, err := ReadTaskPermissions(project, []string{"none"}); (err != nil) != (scope == "managed") {
				t.Errorf("%s, %s, no sources: %v", scope, name, err)
			}
			if name != "wrong type" && (scope == SourceUser || scope == "managed") {
				if s, err := SandboxSetting(); err == nil {
					t.Errorf("%s, %s: sandbox %+v", scope, name, s)
				}
			}
		}
	}
	project, _ := settledFiles(t)
	if p, err := ReadTaskPermissions(project, nil); err != nil || len(p.Deny) != 0 {
		t.Errorf("missing files: %+v %v", p, err)
	}
}

// An editor empties the file, or moves it away, before the new one is there.
// Neither fails a turn, nor starts one without the rules.
func TestSettingsBeingSaved(t *testing.T) {
	project, paths := settledFiles(t)
	for name, start := range map[string]func(string){
		"emptied": func(p string) { save(t, p, "") },
		"moved": func(p string) {
			if err := os.Rename(p, p+"~"); err != nil {
				t.Error(err)
			}
		},
	} {
		for scope, path := range paths {
			// On a busy machine the save may come after the reader has given up:
			// that is not what this is about, so it is done again.
			for try := 1; ; try++ {
				save(t, path, denyLs)
				TaskPermissions(project, nil)
				began := time.Now()
				start(path)
				saved := make(chan time.Duration)
				go func() {
					time.Sleep(settlePause * 3 / 2)
					save(t, path, denyLs)
					saved <- time.Since(began)
				}()
				p, err := ReadTaskPermissions(project, nil)
				if late := <-saved > settlePause*(settleTries-2); late && try < 20 {
					continue
				}
				if err != nil || len(p.Deny) != 1 {
					t.Errorf("%s, %s: %+v %v", name, scope, p, err)
				}
				break
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if p, err := ReadTaskPermissions(project, nil); err != nil || len(p.Deny) != 0 {
				t.Errorf("%s, %s, then deleted: %+v %v", name, scope, p, err)
			}
		}
	}
}

// `onlybash config check` lists a file it may not open.
func TestCheckFilesReportsUnreadable(t *testing.T) {
	_, paths := settledFiles(t)
	if err := os.Mkdir(paths[SourceUser], 0o755); err != nil {
		t.Fatal(err)
	}
	if _, problems := CheckFiles(); len(problems) != 1 || problems[0].Path != paths[SourceUser] {
		t.Errorf("%+v", problems)
	}
}
