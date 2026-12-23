package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var switches = map[string]func() bool{
	"webTools": WebToolsEnabled, "spawnSessions": SpawnSessionsEnabled, "acceptRemoteSpawn": AcceptRemoteSpawnEnabled,
	"projectWorkspace": ProjectWorkspaceEnabled, "subagentWorktrees": SubagentWorktreesEnabled,
}

// A switch may be turned off in a file that cannot be read, so it is off.
// It is on by default only when every file can be read.
func TestSwitchesAreOffWhenSettingsAreBroken(t *testing.T) {
	for _, scope := range []string{SourceUser, SourceProject, SourceLocal, "managed"} {
		for how, broken := range map[string]string{
			"syntax": `{"%s":false`, "type": `{"%s":false,"permissions":{"deny":3}}`, "folder": "",
		} {
			for name, on := range switches {
				project, paths := settledFiles(t)
				t.Chdir(project)
				if !on() {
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
				if on() {
					t.Errorf("%s file, %s: %s is on", scope, how, name)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if save(t, path, `{}`); !on() {
					t.Errorf("%s file corrected: %s stays off", scope, name)
				}
			}
		}
	}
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
			if WebToolsEnabled() != (value == "true") {
				t.Fatal("the switch does not work")
			}
			if gone {
				if err := os.Rename(path, path+"~"); err != nil {
					t.Fatal(err)
				}
			} else {
				save(t, path, "")
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				time.Sleep(settlePause * 3 / 2)
				save(t, path, data)
			}()
			if WebToolsEnabled() != (value == "true") {
				t.Errorf("webTools %s, moved away %t: flipped while it was saved", value, gone)
			}
			<-done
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
	if p := SwitchProblem(); p != "" || WebToolsEnabled() {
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
