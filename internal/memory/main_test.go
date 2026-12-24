package memory

import (
	"os"
	"testing"
)

// The person's own rules are read from the home folder: not this machine's.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "onlybash-home-")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(name, home); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
