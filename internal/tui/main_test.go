package tui

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/ownshell"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
	"github.com/jymchng/onlybash/internal/steadytest"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == ownshell.Arg { // a "!" command of a test
		os.Exit(ownshell.Main(os.Args[2:]))
	}
	if n, err := strconv.Atoi(os.Getenv("TEST_CLIPBOARD_TOOL")); err == nil { // TestRunTool's program
		_, _ = os.Stdout.WriteString(strings.Repeat("x", n))
		os.Exit(0)
	}
	steadytest.SeparateConnections()
	// A command that saves a setting must not reach the person's own file.
	dir, err := os.MkdirTemp("", "onlybash-home-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("ONLYBASH_HOME", dir)
	_ = os.Unsetenv(sandbox.InCommand) // the tests act as a person, also when an agent runs them
	startedby.Limited = func() bool { return false }
	wheelNow = func() time.Time { return time.Time{} } // one speed
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
