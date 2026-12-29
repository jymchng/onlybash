package tui

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/steadytest"
)

func TestMain(m *testing.M) {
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
	wheelNow = func() time.Time { return time.Time{} } // one speed
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
