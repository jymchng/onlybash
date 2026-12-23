package client

import (
	"os"
	"testing"

	"github.com/jymchng/onlybash/internal/steadytest"
)

func TestMain(m *testing.M) {
	steadytest.SeparateConnections()
	os.Exit(m.Run())
}
