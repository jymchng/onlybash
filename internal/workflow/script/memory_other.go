//go:build !linux

package script

import "os"

func ownProgram() string {
	exe, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	return exe
}

// watchMemory: only Linux tells how much another process uses without a tool
// for it. Elsewhere the engine's own check is the only one.
func watchMemory(int, int64, <-chan struct{}, func()) {}
