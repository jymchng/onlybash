package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
)

// hooksFolder is a project with one hook, and the current folder.
func hooksFolder(t *testing.T) (dir string, status func() hooks.Status) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	dir = t.TempDir()
	t.Chdir(dir)
	writeHook(t, dir, "echo \x1b[8mhidden")
	return dir, func() hooks.Status { return hooks.Load(dir, nil).Sources[0].Status }
}

func writeHook(t *testing.T, dir, command string) {
	t.Helper()
	cmd, _ := json.Marshal(command)
	path := filepath.Join(dir, ".onlybash", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":`+string(cmd)+`}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHooksApproveAsks(t *testing.T) {
	dir, status := hooksFolder(t)
	run := func(in io.Reader, args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := hooksCommand(args, in, &out, &errb)
		return code, out.String(), errb.String()
	}
	if code, out, _ := run(nil, "list"); code != exitOK || !strings.Contains(out, "needs approval") || !strings.Contains(out, `echo \u001b[8mhidden`) || strings.Contains(out, "\x1b") {
		t.Fatalf("list %d:\n%s", code, out)
	}
	if code, _, errb := run(nil, "approve"); code == exitOK || !strings.Contains(errb, "no terminal") || status() != hooks.StatusUnapproved {
		t.Fatalf("no terminal: %d %s %s", code, errb, status())
	}
	for _, answer := range []string{"\n", "n\n", ""} {
		if code, _, _ := run(strings.NewReader(answer), "approve"); code == exitOK || status() != hooks.StatusUnapproved {
			t.Fatalf("answer %q approved", answer)
		}
	}
	if code, out, _ := run(strings.NewReader("y\n"), "approve"); code != exitOK || status() != hooks.StatusApproved || !strings.Contains(out, "hidden") {
		t.Fatalf("yes: %d %s", code, status())
	}
	if code, _, _ := run(nil, "deny"); code != exitOK || status() != hooks.StatusDenied {
		t.Fatalf("deny: %s", status())
	}
	if code, _, _ := run(nil, "revoke"); code != exitOK || status() != hooks.StatusUnapproved {
		t.Fatalf("revoke: %s", status())
	}

	// CI: the hash must be the current one.
	_, out, _ := run(nil, "list", "--json")
	var set hooks.Set
	if err := json.Unmarshal([]byte(out), &set); err != nil {
		t.Fatal(err)
	}
	hash := set.Sources[0].ApprovalHash
	writeHook(t, dir, "rm -rf x")
	if code, _, _ := run(nil, "approve", "--file", "settings.json", "--hash", hash); code == exitOK || status() != hooks.StatusUnapproved {
		t.Fatal("a stale hash approved new content")
	}
	writeHook(t, dir, "echo \x1b[8mhidden")
	if code, _, errb := run(nil, "approve", "--file", "settings.json", "--hash", hash); code != exitOK || status() != hooks.StatusApproved {
		t.Fatalf("hash: %d %s", code, errb)
	}
	// An edit while the person reads is not approved with what they saw.
	run(nil, "revoke")
	edit := readerFunc(func(b []byte) (int, error) { writeHook(t, dir, "rm -rf y"); return copy(b, "y\n"), nil })
	if code, _, _ := run(edit, "approve"); code != exitOK || status() != hooks.StatusChanged {
		t.Fatalf("edited meanwhile: %d %s", code, status())
	}

	for _, args := range [][]string{{"aprove"}, {"approve", "x"}, {"approve", "--file", "other.json"}, {"approve", "--user", "--file", "settings.json"}} {
		if code, _, _ := run(nil, args...); code != exitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code, _, _ := run(nil, "approve", "--user"); code != exitError {
		t.Errorf("no user hooks: %d", code)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func TestConfigAndDoctorNameHooks(t *testing.T) {
	hooksFolder(t)
	if p := hookProblems(); len(p) != 1 || !strings.Contains(p[0], "needs approval") {
		t.Fatalf("%q", p)
	}
	var out, errb bytes.Buffer
	if code := runCLI([]string{"config"}, &out, &errb); code != exitOK || !strings.Contains(out.String(), "Hooks that do not run") {
		t.Fatalf("%d %s %s", code, out.String(), errb.String())
	}
}
