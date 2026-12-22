package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// S60-11: `onlybash config` says what confines commands.
func TestConfigShowsSandbox(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "")
	t.Chdir(t.TempDir())
	for settings, want := range map[string][]string{
		`{}`: {"sandbox off", "sandboxNetwork false · network: not restricted (local executor)"},
		`{"executor":"docker","sandboxNetwork":true}`: {"sandbox docker container", "sandboxNetwork true · network: on"},
		`{"sandbox":{"mode":"workspace-write"}}`:      {"sandbox workspace-write", "sandboxNetwork false · network: off"},
	} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		got := configText(t)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %q in\n%s", settings, w, got)
			}
		}
	}
}

// configText is the output of `onlybash config` with runs of spaces joined.
func configText(t *testing.T) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := runConfig(nil, &out, &errb); code != 0 {
		t.Fatalf("config: %d %s", code, errb.String())
	}
	var b strings.Builder
	for _, l := range strings.Split(out.String(), "\n") {
		b.WriteString(strings.Join(strings.Fields(l), " ") + "\n")
	}
	return b.String()
}

func TestConfigSaysProjectSandboxIsUnused(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll(filepath.Join(dir, ".onlybash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".onlybash", "settings.json"), []byte(`{"sandbox":{"mode":"read-only"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := configText(t)
	if !strings.Contains(got, "sandbox off") || !strings.Contains(got, "settings.json is not used") {
		t.Errorf("got\n%s", got)
	}
}

// `onlybash sandbox` runs one command under the policy and returns its exit
// code; the command's own flags are left alone.
func TestSandboxCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "")
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := runCLI(append([]string{"sandbox"}, args...), &out, &errb)
		return code, out.String(), errb.String()
	}
	if code, _, _ := run(); code != exitUsage {
		t.Errorf("no command: exit %d", code)
	}
	if code, out, _ := run("--help"); code != exitOK || !strings.Contains(out, "--mode") {
		t.Errorf("help: exit %d %q", code, out)
	}
	if code, _, errOut := run("--mode", "loose", "--", "touch", "ran"); code != exitError || !strings.Contains(errOut, "loose") && !strings.Contains(errOut, "not supported") {
		t.Errorf("unknown mode: exit %d %q", code, errOut)
	}
	code, out, errOut := run("--", "sh", "-c", `echo "$1"; echo x > made; exit 3`, "sh", "--json")
	if code == exitError && strings.Contains(errOut, "nothing was run") || strings.Contains(errOut, "not supported") {
		if os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") == "1" {
			t.Fatal(errOut)
		}
		t.Skip(errOut)
	}
	if code != 3 || out != "--json\n" {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "made")); err != nil {
		t.Error("the workspace was not writable")
	}
	if code, _, _ := run("--", "sh", "-c", "echo x > '"+home+"/settings.json'"); code == 0 {
		t.Error("OnlyBash's settings were writable")
	}
	if code, _, _ := run("--mode", "read-only", "--", "touch", "made2"); code == 0 {
		t.Error("read-only mode wrote")
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
		t.Error("a command ran under an unknown mode")
	}
}
