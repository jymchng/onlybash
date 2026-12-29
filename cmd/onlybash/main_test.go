package main

import (
	"os"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
	"github.com/jymchng/onlybash/internal/steadytest"
)

// TestMain points ONLYBASH_HOME at an empty directory so the developer's
// ~/.onlybash/settings.json never leaks into tests.
func TestMain(m *testing.M) {
	// Code that starts the per-user daemon runs os.Executable, which here is
	// this test binary. Without this check a started "daemon" would run every
	// test again, start another, and so on until the machine has no memory.
	if len(os.Args) > 1 && os.Args[1] == "server" {
		os.Exit(1)
	}
	// The sandbox helper is this binary too.
	if len(os.Args) > 1 && os.Args[1] == sandbox.HelperArg {
		os.Exit(sandbox.RunHelper(os.Args[2:]))
	}
	dir, err := os.MkdirTemp("", "onlybash-home-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("ONLYBASH_HOME", dir)
	// The tests act as a person, also when an agent runs them.
	_ = os.Unsetenv(sandbox.InCommand)
	startedby.Limited = func() bool { return false }
	// The tests start in this repository, where --bg needs its trust.
	if q, err := config.AskAboutFolder("."); err == nil && q != nil {
		if err := q.Answer(true); err != nil {
			panic(err)
		}
	}
	// Never start a per-user daemon from tests.
	if os.Getenv("ONLYBASH_SERVER") == "" {
		_ = os.Setenv("ONLYBASH_SERVER", "http://127.0.0.1:1")
	}
	steadytest.SeparateConnections()
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
