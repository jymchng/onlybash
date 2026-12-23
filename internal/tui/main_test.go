package tui

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/steadytest"
)

func TestMain(m *testing.M) {
	if n, err := strconv.Atoi(os.Getenv("TEST_CLIPBOARD_TOOL")); err == nil { // TestRunTool's program
		_, _ = os.Stdout.WriteString(strings.Repeat("x", n))
		os.Exit(0)
	}
	steadytest.SeparateConnections()
	os.Exit(m.Run())
}
