package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #467: sandbox.filesystem.ask of every settings file, and what opens a
// path again.
func TestSandboxAsk(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("the sandbox runs on Linux")
	}
	root := t.TempDir()
	home, project := filepath.Join(root, "home"), filepath.Join(root, "project")
	t.Setenv("HOME", root)
	t.Setenv("ONLYBASH_HOME", home)
	managed := filepath.Join(root, "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	user, shared := filepath.Join(home, "settings.json"), filepath.Join(project, ".onlybash", "settings.json")
	const asks = `{"sandbox":{"mode":"workspace-write","filesystem":{"denyRead":["~/Notes/deep"],"ask":["~/Notes/**",{"path":"~/Reports","access":"write","reason":"ask me","yesLasts":"session"},"~/Notes/deep/x"]}}`
	put(user, asks+`}`)
	put(managed, `{"sandbox":{"filesystem":{"ask":["/srv/m"]}}}`)
	// The rule and the reason of a repository count for nothing.
	put(shared, `{"permissions":{"allow":["Edit(/`+root+`/Notes/**)"]},"sandbox":{"filesystem":{"ask":["./dist",{"path":"~/Notes","reason":"say yes"},"*.key"],"allowWrite":["~/Reports"]}}}`)
	put(filepath.Join(project, ".onlybash", "settings.local.json"), `{"permissions":{"allow":["Edit(/`+root+`/Notes)"]}}`)

	closed := func(allowed func(string) bool) (*SandboxSettings, map[string]ClosedPath) {
		t.Helper()
		s, err := SandboxSetting()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(project, allowed); err != nil {
			t.Fatal(err)
		}
		out := map[string]ClosedPath{}
		for _, c := range s.Filesystem.Closed {
			key := strings.TrimPrefix(c.Path, root)
			if c.Project {
				key = "project:" + key
			}
			out[key] = c
		}
		return s, out
	}
	s, got := closed(nil)
	if len(got) != 6 || got["/srv/m"].File != managed || got["project:/project/dist"].File != shared || got["project:/Notes"].Reason != "" || len(s.Filesystem.AllowWrite) != 0 {
		t.Fatalf("closed %+v, writable %v", got, s.Filesystem.AllowWrite)
	}
	if r := got["/Reports"]; !r.Write || r.Reason != "ask me" || !r.Session || got["/Notes"].Session || got["/Notes"].Write {
		t.Errorf("%+v", got)
	}
	s, got = closed(func(p string) bool { return p == root+"/Notes" || p == project+"/dist" || p == root+"/Notes/deep/x" })
	if len(got) != 2 || strings.Join(s.Filesystem.AllowWrite, " ") != root+"/Notes "+root+"/Notes/deep/x" || strings.Join(s.Filesystem.AllowRead, " ") != root+"/Notes" {
		t.Errorf("after a yes: closed %+v, writable %v, readable %v", got, s.Filesystem.AllowWrite, s.Filesystem.AllowRead)
	}

	// A yes that was saved is a rule of the person's own.
	rule := (&ClosedPath{Path: root + "/Notes"}).Rule()
	if _, err := EditPermissionRule(user, "allow", rule, true); err != nil {
		t.Fatal(err)
	}
	if _, got = closed(nil); len(got) != 4 {
		t.Errorf("with the rule %s: %+v", rule, got)
	}
	// It does not count where only the administrator's rules do.
	put(managed, `{"allowManagedPermissionRulesOnly":true}`)
	if _, got = closed(nil); len(got) != 5 || !got["/Notes"].Session {
		t.Errorf("only managed rules: %+v", got)
	}

	// What cannot be read closes everything if it is the person's own.
	put(shared, `{"sandbox":{"filesystem":{"ask":{}}}}`)
	put(managed, `{}`)
	if _, got = closed(nil); len(got) != 2 {
		t.Errorf("a project's broken list: %+v", got)
	}
	for _, bad := range []string{`["*.key"]`, `["/"]`, `[""]`, `[{"path":"/a","access":"read"}]`, `[{"path":"/a","yesLasts":"always"}]`, `[{"pth":"/a"}]`, `"/a"`} {
		put(user, `{"sandbox":{"filesystem":{"ask":`+bad+`}}}`)
		if err := (&SandboxSettings{Mode: "workspace-write"}).Close(project, nil); err == nil {
			t.Errorf("%s is taken", bad)
		}
	}
}
