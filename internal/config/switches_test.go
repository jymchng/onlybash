package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

var switches = map[string]func(Switches) bool{
	"webTools":          func(w Switches) bool { return w.WebTools },
	"spawnSessions":     func(w Switches) bool { return w.SpawnSessions },
	"acceptRemoteSpawn": func(w Switches) bool { return w.AcceptRemoteSpawn },
	"projectWorkspace":  func(w Switches) bool { return w.ProjectWorkspace },
	"subagentWorktrees": func(w Switches) bool { return w.SubagentWorktrees },
}

// isOn reads one switch for a run without a project.
func isOn(name string) bool {
	w, _ := ReadSwitches("", nil)
	return switches[name](w)
}

// A switch may be turned off in a file that cannot be read, so it is off.
// It is on by default only when every file can be read.
func TestSwitchesAreOffWhenSettingsAreBroken(t *testing.T) {
	for _, scope := range []string{SourceUser, SourceProject, SourceLocal, "managed"} {
		for how, broken := range map[string]string{
			"syntax": `{"%s":false`, "type": `{"%s":false,"permissions":{"deny":3}}`, "folder": "",
		} {
			for name := range switches {
				project, paths := settledFiles(t)
				t.Chdir(project)
				if !isOn(name) {
					t.Fatalf("%s is off without any settings", name)
				}
				path := paths[scope]
				if how == "folder" {
					if err := os.Mkdir(path, 0o755); err != nil {
						t.Fatal(err)
					}
				} else {
					save(t, path, broken[:2]+name+broken[4:])
				}
				if isOn(name) {
					t.Errorf("%s file, %s: %s is on", scope, how, name)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if save(t, path, `{}`); !isOn(name) {
					t.Errorf("%s file corrected: %s stays off", scope, name)
				}
			}
		}
	}
}

// whileSaved runs read, and saves the file between read's second pause and its
// third. The clock is a fake one: with a real one the save came after the
// reader had given up, now and then, on a busy machine.
func whileSaved(t *testing.T, path, data string, read func()) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		go func() {
			time.Sleep(settlePause * 3 / 2)
			save(t, path, data)
		}()
		read()
	})
}

// A file that is just being saved does not flip a switch, in either
// direction.
func TestSwitchesWhileSettingsAreSaved(t *testing.T) {
	for _, value := range []string{"true", "false"} {
		for _, gone := range []bool{false, true} {
			_, paths := settledFiles(t)
			t.Chdir(filepath.Dir(paths[SourceUser]))
			path, data := paths[SourceUser], `{"webTools":`+value+`}`
			save(t, path, data)
			if isOn("webTools") != (value == "true") {
				t.Fatal("the switch does not work")
			}
			if gone {
				if err := os.Rename(path, path+"~"); err != nil {
					t.Fatal(err)
				}
			} else {
				save(t, path, "")
			}
			whileSaved(t, path, data, func() {
				if isOn("webTools") != (value == "true") {
					t.Errorf("webTools %s, moved away %t: flipped while it was saved", value, gone)
				}
			})
		}
	}
}

// The reason is named, and gone once the file is corrected.
func TestSwitchProblem(t *testing.T) {
	project, paths := settledFiles(t)
	t.Chdir(project)
	if p := SwitchProblem(); p != "" {
		t.Error(p)
	}
	save(t, paths["managed"], `{`)
	if p := SwitchProblem(); !strings.Contains(p, paths["managed"]) || !strings.Contains(p, "acceptRemoteSpawn") || !strings.Contains(p, "onlybash config check") {
		t.Error(p)
	}
	save(t, paths["managed"], `{"webTools":false}`)
	if p := SwitchProblem(); p != "" || isOn("webTools") {
		t.Errorf("%q, or on again", p)
	}
}

// A skill hidden in the user's file stays hidden beside an unknown key.
func TestUnknownKeysKeepSkillOverrides(t *testing.T) {
	project, paths := settledFiles(t)
	save(t, paths[SourceUser], `{"futureKey":1,"skillOverrides":{"deploy":"off"}}`)
	if o, err := SkillOverrides(project); err != nil || o["deploy"] != "off" {
		t.Errorf("%v %v", o, err)
	}
}

// A project's file turns each switch off for that project alone, and none on.
func TestProjectFilesNarrowSwitches(t *testing.T) {
	for name := range switches {
		for _, scope := range []string{SourceProject, SourceLocal} {
			project, paths := settledFiles(t)
			read := func(dir string, sources ...string) bool {
				w, err := ReadSwitches(dir, sources)
				if err != nil {
					t.Fatal(err)
				}
				return switches[name](w)
			}
			save(t, paths[scope], `{"`+name+`":false}`)
			if read(project) || !read(project, SourceUser) || !read(t.TempDir()) || !read("") {
				t.Errorf("%s off in the %s file: here %t, left out %t, elsewhere %t, no project %t", name, scope,
					read(project), read(project, SourceUser), read(t.TempDir()), read(""))
			}
			save(t, paths[scope], `{"`+name+`":true}`)
			for _, own := range []string{SourceUser, "managed"} {
				save(t, paths[own], `{"`+name+`":false}`)
				if read(project) {
					t.Errorf("%s: the %s file turned on what the %s one turned off", name, scope, own)
				}
				save(t, paths[own], `{}`)
			}
			save(t, paths[scope], `{`)
			if w, err := ReadSwitches(project, nil); err == nil || w != (Switches{}) {
				t.Errorf("broken %s file: %+v %v", scope, w, err)
			}
		}
	}
}

// The same holds for a server started in the project's folder, and the person
// is told that the key is not used.
func TestServerFolderCannotTurnSwitchesOn(t *testing.T) {
	for name := range switches {
		for _, scope := range []string{SourceProject, SourceLocal} {
			project, paths := settledFiles(t)
			t.Chdir(project)
			// In a checkout an untracked settings.local.json is the person's own.
			if out, err := exec.Command("git", "init", "-q", project).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			save(t, paths[SourceUser], `{"`+name+`":false}`)
			save(t, paths[scope], `{"`+name+`":true}`)
			if isOn(name) {
				t.Errorf("%s: the %s file turned it on", name, scope)
			}
			if d := DroppedSettings(); len(d) != 1 || !strings.Contains(d[0].String(), name) ||
				scope == SourceLocal && !strings.Contains(d[0].String(), "cannot turn on") {
				t.Errorf("%s in the %s file: warnings %v", name, scope, d)
			}
			save(t, paths[SourceUser], `{}`)
			if d := DroppedSettings(); !isOn(name) || scope == SourceLocal && len(d) != 0 {
				t.Errorf("%s: on by default, but %t; warnings %v", name, isOn(name), d)
			}
		}
	}
}

// disableSkillShellExecution is the other way round: any file turns it on,
// only the administrator's turns it off again, and a file that cannot be read
// counts as on.
func TestSkillCommandsSwitch(t *testing.T) {
	for _, scope := range []string{SourceUser, SourceProject, SourceLocal, "managed"} {
		for _, broken := range []bool{false, true} {
			project, paths := settledFiles(t)
			t.Chdir(project)
			on := func() bool { w, _ := ReadSwitches(project, nil); return w.SkillCommands }
			if !on() {
				t.Fatal("off without any settings")
			}
			for of, p := range paths {
				if of == "managed" && scope == SourceUser {
					continue
				}
				save(t, p, `{"disableSkillShellExecution":false}`)
			}
			if !on() {
				t.Errorf("off although every file says false")
			}
			text := `{"disableSkillShellExecution":true}`
			if broken {
				text = text[:20]
			}
			if save(t, paths[scope], text); on() {
				t.Errorf("%s file, broken %v: another file turned them on again", scope, broken)
			}
		}
	}
}
