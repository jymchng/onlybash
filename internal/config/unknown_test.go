package config

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const newerSettings = `{"futureKey":1,"permissions":{"deny":["Bash(ls)"],"dney":["Bash(rm *)"]}}`

// A key this version does not know does not stop a turn, and the rules
// beside it hold, whoever's file it is.
func TestUnknownKeysKeepTheRules(t *testing.T) {
	for _, scope := range []string{SourceUser, SourceProject, SourceLocal, "managed"} {
		project, paths := settledFiles(t)
		save(t, paths[scope], newerSettings)
		p, err := ReadTaskPermissions(project, nil)
		if err != nil || !reflect.DeepEqual(p.Deny, []string{"Bash(ls)"}) {
			t.Errorf("%s: %+v %v", scope, p, err)
		}
		if err := CheckTaskPermissions(project, nil); err != nil {
			t.Errorf("%s: %v", scope, err)
		}
		if rules := PermissionRules(project, nil); len(rules) != 1 || rules[0].Rule != "Bash(ls)" {
			t.Errorf("%s: /permissions lists %+v", scope, rules)
		}
		if d := UnknownSettings(project); len(d) != 1 || !strings.Contains(d[0].String(), `permissions.dney (did you mean "deny"?)`) {
			t.Errorf("%s: %v", scope, d)
		}
	}
}

// At the start of a command a project's file is reported and used; the
// person's and the administrator's own are still refused.
func TestUnknownKeysWhenLoading(t *testing.T) {
	project, paths := settledFiles(t)
	t.Chdir(project)
	save(t, paths[SourceProject], `{"theme":"light","apiKeyHelper":"x",`+newerSettings[1:])
	st, err := LoadSettings()
	if err != nil || st.Theme != "light" || st.Permissions == nil || len(st.Permissions.Deny) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	var said []string
	for _, d := range DroppedSettings() {
		said = append(said, d.String())
	}
	if all := strings.Join(said, "\n"); len(said) != 2 || !strings.Contains(all, "futureKey") || !strings.Contains(all, `did you mean "deny"?`) || !strings.Contains(all, "apiKeyHelper") {
		t.Errorf("warnings: %q", said)
	}
	if _, problems := CheckFiles(); len(problems) != 1 || !strings.Contains(problems[0].Errors[0].Error(), "futureKey") ||
		!strings.Contains(problems[0].Errors[0].Error(), "permissions.dney") {
		t.Errorf("config check: %+v", problems)
	}
	for _, scope := range []string{SourceUser, "managed"} {
		_, paths := settledFiles(t)
		save(t, paths[scope], newerSettings)
		if _, err := LoadSettings(); err == nil || !strings.Contains(err.Error(), paths[scope]) || !strings.Contains(err.Error(), "unknown field") {
			t.Errorf("%s: %v", scope, err)
		}
	}
}

// A switch that is off stays off beside an unknown key, now that such a file
// does not stop the turn.
func TestUnknownKeysKeepTheSwitches(t *testing.T) {
	for _, scope := range []string{SourceUser, SourceProject, SourceLocal, "managed"} {
		project, paths := settledFiles(t)
		t.Chdir(project)
		save(t, paths[scope], `{"futureKey":1,"webTools":false,"spawnSessions":false,"acceptRemoteSpawn":false,"projectWorkspace":false,"subagentWorktrees":false}`)
		for name, on := range map[string]func() bool{
			"webTools": WebToolsEnabled, "spawnSessions": SpawnSessionsEnabled, "acceptRemoteSpawn": AcceptRemoteSpawnEnabled,
			"projectWorkspace": ProjectWorkspaceEnabled, "subagentWorktrees": SubagentWorktreesEnabled,
		} {
			if on() {
				t.Errorf("%s: %s is on", scope, name)
			}
		}
	}
}

// An unknown key beside the sandbox leaves it on; one inside it may have
// been a restriction, so nothing runs.
func TestUnknownKeysAndTheSandbox(t *testing.T) {
	sandboxFiles(t, `{"futureKey":1,"sandbox":{"mode":"read-only"}}`, "", "")
	if s, err := SandboxSetting(); err != nil || s.ModeName() != sandboxReadOnly {
		t.Errorf("%+v %v", s, err)
	}
	sandboxFiles(t, `{"sandbox":{"mode":"read-only","filesystem":{"denyRaed":["/x"]}}}`, "", "")
	if s, err := SandboxSetting(); err == nil {
		t.Errorf("accepted as %+v", s)
	}
}

// unknownKeys finds a key exactly when encoding/json's own check does.
func TestUnknownKeysMatchTheDecoder(t *testing.T) {
	for data, want := range map[string]string{
		`{}`:                                   "",
		`null`:                                 "",
		`{"Model":"m","permissions":null}`:     "",
		`{"$comment":["a"],"env":{"ANY":"x"}}`: "",
		`{"enabledPlugins":{"a@b":true}}`:      "",
		`{"modle":"m"}`:                        "modle", // model or mode?
		`{"themee":"x"}`:                       `themee (did you mean "theme"?)`,
		`{"zzz":1}`:                            "zzz",
		`{"providers":{"gw":{"api":"openai","baseURI":"u"}}}`: `providers.gw.baseURI (did you mean "baseUrl"?)`,
		`{"mcpServers":{"s":{"command":"c","zzzzzz":1}}}`:     "mcpServers.s.zzzzzz",
	} {
		dec := json.NewDecoder(bytes.NewReader([]byte(data)))
		dec.DisallowUnknownFields()
		var s Settings
		strict := dec.Decode(&s)
		got := unknownKeys([]byte(data), reflect.TypeFor[Settings](), "")
		if unknownList(got, 9) != want || (strict != nil) != (len(got) > 0) {
			t.Errorf("%s: %v, want %s; the decoder says %v", data, got, want, strict)
		}
	}
}
