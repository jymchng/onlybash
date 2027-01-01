package config

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWhatTightens(t *testing.T) {
	for _, c := range []struct{ in, want, left string }{
		{"", "", ""},
		{`{"permissions":{"deny":["A"],"ask":["B"],"disableAutoMode":"disable"}}`, `{"permissions":{"ask":["B"],"deny":["A"],"disableAutoMode":"disable"}}`, ""},
		{`{"permissions":{"allow":["A"],"additionalDirectories":["/"]}}`, "", "permissions.additionalDirectories permissions.allow"},
		{`{"disableAllHooks":true,"webTools":false,"autoCompact":false}`, `{"autoCompact":false,"webTools":false}`, "disableAllHooks"},
		{`{"language":"de","outputStyle":"x","attribution":{"commit":"y"},"includeCoAuthoredBy":false,"fallbackModel":["m"]}`, "", "attribution fallbackModel includeCoAuthoredBy language outputStyle"},
		{`{"webTools":true,"autoMode":{"allow":["all"]}}`, "", "autoMode webTools"},
		{`{"sandbox":{"mode":"read-only"}}`, `{"sandbox":{"autoAllow":false,"mode":"read-only"}}`, ""},
		{`{"sandbox":{"mode":"read-only","autoAllow":true}}`, `{"sandbox":{"autoAllow":false,"mode":"read-only"}}`, "sandbox.autoAllow"},
	} {
		got, left, err := WhatTightens(c.in)
		if err != nil || got != c.want || strings.Join(left, " ") != c.left {
			t.Errorf("%s: %s, left out %q, %v", c.in, got, left, err)
		}
	}
}

// Of a sandbox only what makes it stricter counts, whether the conversation has
// its own one from the settings file or from its --settings.
func TestWhatTightensOfASandbox(t *testing.T) {
	_, paths := settledFiles(t)
	disk := filepath.ToSlash(filepath.VolumeName(t.TempDir())) // on Windows "/own" alone is no absolute path
	onDisk := func(s string) string { return strings.ReplaceAll(s, `"/`, `"`+disk+`/`) }
	// with is the sandbox of a prompt with a program's part in a conversation.
	with := func(file, flag, program string) (s *SandboxSettings, left string) {
		t.Helper()
		file, flag, program = onDisk(file), onDisk(flag), onDisk(program)
		save(t, paths[SourceUser], `{"sandbox":`+file+`}`)
		out, names, err := WhatTightens(`{"sandbox":` + program + `}`)
		if err != nil {
			t.Fatal(err)
		}
		if flag != "" {
			flag = `{"sandbox":` + flag + `}`
		}
		if out, err = StricterTaskFlag(out, flag); err != nil {
			t.Fatal(err)
		}
		f, err := ParseTaskFlag(out, false)
		if err != nil {
			t.Fatal(err)
		}
		if s, err = SandboxSetting(f); err != nil {
			t.Fatal(err)
		}
		return s, strings.Join(names, " ")
	}
	const base = `{"mode":"workspace-write","allowUnsandboxed":false,"filesystem":{"denyRead":["/own"]}}`
	for program, name := range map[string]string{
		`{"excludedCommands":["touch *"]}`:                         "sandbox.excludedCommands",
		`{"filesystem":{"allowWrite":["/wide"]}}`:                  "sandbox.filesystem.allowWrite",
		`{"filesystem":{"allowRead":["~/.ssh"]}}`:                  "sandbox.filesystem.allowRead",
		`{"credentials":{"preset":"none"}}`:                        "sandbox.credentials.preset",
		`{"backend":"landlock"}`:                                   "sandbox.backend",
		`{"network":{"allowedDomains":["a.test"]}}`:                "sandbox.network.allowedDomains",
		`{"allowUnsandboxed":true}`:                                "sandbox.allowUnsandboxed",
		`{"autoAllow":true}`:                                       "sandbox.autoAllow",
		`{"failIfUnavailable":false}`:                              "sandbox.failIfUnavailable",
		`{"protectGit":"hooks"}`:                                   "sandbox.protectGit",
		`{"mode":"off"}`:                                           "sandbox.mode",
		`{"enabled":false}`:                                        "sandbox.mode",
		`{"filesystem":{"ask":[{"path":"/x","reason":"r"}]}}`:      "sandbox.filesystem.ask",
		`{"credentials":{"envVars":[{"name":"X","mode":"deny"}]}}`: "sandbox.credentials.envVars",
		`{"credentials":{"files":[{"path":"/x","mode":"mask"}]}}`:  "sandbox.credentials.files",
		`{"allowManagedExcludedCommandsOnly":true}`:                "sandbox.allowManagedExcludedCommandsOnly",
		`{"network":{"allowManagedDomainsOnly":true}}`:             "sandbox.network.allowManagedDomainsOnly",
	} {
		// The same key beside one that turns a sandbox on, which takes another way.
		on := strings.Replace(program, "{", `{"mode":"workspace-write",`, 1)
		if strings.Contains(program, "mode\":\"off") || strings.Contains(program, "enabled") {
			on = program
		}
		for setup, c := range map[string][2]string{"by the settings file": {base, ""}, "by --settings": {"{}", base}} {
			for _, p := range []string{program, on} {
				s, left := with(c[0], c[1], p)
				was, _ := with(c[0], c[1], `{}`)
				if p == on && p != program {
					was, _ = with(c[0], c[1], `{"mode":"workspace-write"}`)
				}
				a, _ := json.Marshal(s)
				b, _ := json.Marshal(was)
				if string(a) != string(b) || !s.On() || !s.HidesLogins() {
					t.Errorf("%s, %s: %s, it was %s", setup, p, a, b)
				}
				// Without a mode or "enabled" most of it is not read at all, of nobody.
				if left != name && (strings.HasPrefix(p, `{"mode":"`) || left != "") {
					t.Errorf("%s: left out %q, want %s", p, left, name)
				}
			}
		}
		// Where there is none it allows nothing either.
		if s, _ := with("{}", "", on); s.AutoAllowed() || s != nil && (len(s.ExcludedCommands)+len(s.Filesystem.AllowWrite)+len(s.Filesystem.AllowRead)+len(s.Network.AllowedDomains) > 0 || !s.HidesLogins() || s.Backend != "") {
			t.Errorf("none, %s: %+v", on, s)
		}
	}

	for program, holds := range map[string]func(*SandboxSettings) bool{
		`{"mode":"read-only"}`:       func(s *SandboxSettings) bool { return s.Mode == sandboxReadOnly },
		`{"allowUnsandboxed":false}`: func(s *SandboxSettings) bool { return !s.UnsandboxedAllowed() },
		`{"autoAllow":false}`:        func(s *SandboxSettings) bool { return !s.AutoAllowed() },
		`{"protectGit":"all"}`:       func(s *SandboxSettings) bool { return s.ProtectGit == "all" },
		`{"failIfUnavailable":true}`: func(s *SandboxSettings) bool { return s.FailIfUnavailable != nil && *s.FailIfUnavailable },
		`{"filesystem":{"denyRead":["/new"]}}`: func(s *SandboxSettings) bool {
			return reflect.DeepEqual(toSet(s.Filesystem.DenyRead), toSet([]string{disk + "/own", disk + "/new"}))
		},
		`{"filesystem":{"denyWrite":["/new"]}}`:                   func(s *SandboxSettings) bool { return len(s.Filesystem.DenyWrite) == 1 },
		`{"network":{"deniedDomains":["a.test"]}}`:                func(s *SandboxSettings) bool { return len(s.Network.DeniedDomains) == 1 },
		`{"network":{"strictAllowlist":true}}`:                    func(s *SandboxSettings) bool { return s.Network.Closed() },
		`{"credentials":{"files":[{"path":"/x","mode":"deny"}]}}`: func(s *SandboxSettings) bool { return len(s.Credentials.Files) == 1 },
		`{"credentials":{"preset":"standard"}}`:                   func(s *SandboxSettings) bool { return s.HidesLogins() },
	} {
		if !strings.Contains(program, "mode\":\"read") {
			program = strings.Replace(program, "{", `{"mode":"workspace-write",`, 1)
		}
		loose := `{"mode":"workspace-write","autoAllow":true,"failIfUnavailable":false,"credentials":{"preset":"none"},"filesystem":{"denyRead":["/own"]}}`
		for setup, c := range map[string][2]string{"by the settings file": {loose, ""}, "by --settings": {"{}", loose}} {
			if s, left := with(c[0], c[1], program); left != "" || !holds(s) {
				t.Errorf("%s, %s: left out %q, %+v", setup, program, left, s)
			}
		}
	}

	// One that it turns on lets no command run without the question.
	for file, flag := range map[string]string{
		`{}`: "", `{"mode":"off","autoAllow":true}`: "", `{"autoAllow":true}`: `{"autoAllow":true}`,
		`{"backend":"auto"}`: `{"mode":"off","autoAllow":true}`,
	} {
		for _, p := range []string{`{"mode":"workspace-write"}`, `{"enabled":true}`, `{"mode":"read-only","autoAllow":true}`} {
			if s, _ := with(file, flag, p); !s.On() || s.AutoAllowed() {
				t.Errorf("%s and %s in a conversation with %s, %s: %+v", p, "no sandbox", file, flag, s)
			}
		}
	}
}

func toSet(list []string) map[string]bool {
	out := map[string]bool{}
	for _, v := range list {
		out[filepath.ToSlash(v)] = true
	}
	return out
}
