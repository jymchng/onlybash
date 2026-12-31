//go:build !linux

package sandbox

import "context"

// Elsewhere a thread is no process, so commands cannot take the daemon's.

func waitForRoom(context.Context) (leave func(), err error) { return func() {}, nil }

func leaveRoom(int) {}

// LowLimits says which limits of this process are too low for hundreds of turns.
func LowLimits() []string { return nil }

// TakeThreads is for where a thread counts as a process.
func TakeThreads() {}
