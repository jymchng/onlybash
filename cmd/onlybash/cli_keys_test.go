package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
)

// A key in the wrong place of a command is in no message.
func TestKeyInTheWrongPlace(t *testing.T) {
	old := loadedConfig
	loadedConfig = func() *config.Config { c, _ := config.Load(); return c }
	t.Cleanup(func() { loadedConfig = old })
	const long, short = "sk-fake-0123456789abcdefghij", "abcdefghi"
	for _, args := range []string{
		"auth KEY", "auth login KEY", "auth login --key openai KEY", "auth login openai KEY", "auth login KEY openai",
		"auth login --key KEY", "auth logout KEY", "auth login openai --key KEY", "auth login --key KEY openai",
	} {
		for _, key := range []string{long, short} {
			t.Setenv("ONLYBASH_HOME", t.TempDir())
			var out, errb bytes.Buffer
			runCLI(strings.Fields(strings.ReplaceAll(args, "KEY", key)), &out, &errb)
			if said := out.String() + errb.String(); said == "" || strings.Contains(said, key) || strings.Contains(said, key[:6]) {
				t.Errorf("%s: %s", args, said)
			}
		}
	}
	for _, args := range []string{"config KEY", "config get KEY", "config set provider KEY", "remote KEY", "remote login KEY", "auth"} {
		t.Setenv("ONLYBASH_HOME", t.TempDir())
		if args == "auth" {
			_ = config.SetSetting("provider", long)
		}
		var out, errb bytes.Buffer
		runCLI(strings.Fields(strings.ReplaceAll(args, "KEY", long)), &out, &errb)
		if said := out.String() + errb.String(); said == "" || strings.Contains(said, long) {
			t.Errorf("%s: %s", args, said)
		}
	}
}

func TestAuthStatusTakesNothing(t *testing.T) {
	for _, args := range [][]string{{"auth", "status", "--nonsense"}, {"auth", "list", "x"}} {
		var out, errb bytes.Buffer
		if code := runCLI(args, &out, &errb); code != exitUsage || out.Len() != 0 {
			t.Errorf("%q: %d %s", args, code, out.String())
		}
	}
}

// The help's --key KEY works before the name too.
func TestKeyBeforeTheName(t *testing.T) {
	for _, args := range [][]string{{"--key", "abcdefghi", "openai"}, {"openai", "--key", "abcdefghi"}, {"--key=abcdefghi", "openai"}} {
		home := t.TempDir()
		t.Setenv("ONLYBASH_HOME", home)
		var out, errb bytes.Buffer
		code := runCLI(append([]string{"auth", "login"}, args...), &out, &errb)
		if got := auth.NewStore(home).APIKey("openai"); code != exitOK || got != "abcdefghi" {
			t.Errorf("%q: %d %q %s", args, code, got, errb.String())
		}
		if !strings.Contains(out.String(), "Stored key (hidden) for openai") {
			t.Errorf("%s", out.String())
		}
	}
}
