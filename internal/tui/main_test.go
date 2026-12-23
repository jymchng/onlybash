package tui

import (
	"os"
	"testing"

	"github.com/jymchng/onlybash/internal/steadytest"
)

func TestMain(m *testing.M) {
	steadytest.SeparateConnections()
	// A command that saves a setting must not reach the person's own file.
	dir, err := os.MkdirTemp("", "onlybash-home-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("ONLYBASH_HOME", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
