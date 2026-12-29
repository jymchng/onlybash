package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
)

func TestAutoModeCommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv(sandbox.InCommand, "")
	managed := filepath.Join(t.TempDir(), "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errOut bytes.Buffer
		code := runAutoMode(args, &out, &errOut)
		return code, out.String(), errOut.String()
	}
	lists := func(args ...string) (l map[string][]string) {
		t.Helper()
		code, out, errOut := run(args...)
		if err := json.Unmarshal([]byte(out), &l); err != nil || code != exitOK || len(l) != 4 {
			t.Fatalf("%v: %d %v\n%s%s", args, code, err, out, errOut)
		}
		return l
	}
	builtin := lists("defaults")
	if l := lists("defaults", "--label", "git DESTR"); len(l["soft_deny"]) != 1 || l["allow"] == nil || len(l["allow"]) != 0 {
		t.Errorf("--label: %v", l)
	}
	if l := lists("config"); len(l["soft_deny"]) != len(builtin["soft_deny"]) {
		t.Errorf("nothing set: %v", l)
	}
	settings := filepath.Join(home, "settings.json")
	save := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	save(settings, `{"theme":"dark","autoMode":{"allow":["$defaults","Mine: a <rule>"],"hard_deny":["Only this"]}}`)
	save(managed, `{"autoMode":{"hard_deny":["Theirs"]}}`)
	l := lists("config")
	if len(l["allow"]) != len(builtin["allow"])+1 || strings.Join(l["hard_deny"], "|") != "Only this|Theirs" || !strings.Contains(strings.Join(l["allow"], ""), "a <rule>") {
		t.Errorf("config: %v", l)
	}
	if len(lists("defaults")["allow"]) != len(builtin["allow"]) {
		t.Error("the settings changed the defaults")
	}

	// critique sends the person's rules to the model, without tools.
	var asked []string
	chat := subcommands["chat"]
	defer func() { subcommands["chat"] = chat }()
	subcommands["chat"] = func(args []string, _, _ io.Writer) int { asked = args; return exitOK }
	if code, _, _ := run("critique"); code != exitOK || len(asked) != 5 || asked[2] != "" || !strings.Contains(asked[4], "a \\u003crule") || strings.Contains(asked[4], "Theirs") {
		t.Errorf("critique: %q", asked)
	}

	// reset asks, is not the agent's, and leaves the rest.
	t.Setenv(sandbox.InCommand, "1")
	if code, _, _ := run("reset", "--yes"); code == exitOK {
		t.Error("a command of the agent can reset")
	}
	t.Setenv(sandbox.InCommand, "")
	var out bytes.Buffer
	if code := resetRules(strings.NewReader("n\n"), false, &out, &out); code == exitOK || !strings.Contains(out.String(), "allow: 2") {
		t.Errorf("no: %d %s", code, out.String())
	}
	if has, err := config.HasAutoMode(); err != nil || !has {
		t.Errorf("no changed it: %v %v", has, err)
	}
	if code := resetRules(strings.NewReader("y\n"), false, &out, &out); code != exitOK {
		t.Errorf("yes: %d %s", code, out.String())
	}
	if data, _ := os.ReadFile(settings); !strings.Contains(string(data), "dark") || strings.Contains(string(data), "autoMode") {
		t.Errorf("%s", data)
	}
	if got := lists("config")["hard_deny"]; strings.Join(got, "|") != "Theirs" {
		t.Errorf("after the reset: %q", got)
	}
	asked = nil
	if code, out, _ := run("critique"); code != exitOK || asked != nil || !strings.Contains(out, "no autoMode rules") {
		t.Errorf("critique of nothing: %s", out)
	}
	if code, out, _ := run("reset", "-y"); code != exitOK || !strings.Contains(out, "nothing to reset") {
		t.Errorf("again: %s", out)
	}
	for _, args := range [][]string{{"else"}, {"defaults", "--yes"}, {"config", "--label"}, {"reset", "--label", "x"}} {
		if code, _, _ := run(args...); code == exitOK {
			t.Errorf("%v is taken", args)
		}
	}
	save(settings, `{"autoMode":`)
	if code, _, _ := run("config"); code == exitOK {
		t.Error("a broken file is passed over")
	}
}
