package sandbox

import (
	"context"
	"os/exec"
	"sync"
)

// The daemon keeps which conversation it started a command for, by the process
// of the command, so that it can tell for whom a program below it speaks. The
// environment does not say it: a command can change that.

type ownerKey struct{}

// For has commands that start under ctx belong to a session.
func For(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, ownerKey{}, sessionID)
}

// OwnerIn is the session that For named, "" for none.
func OwnerIn(ctx context.Context) string {
	id, _ := ctx.Value(ownerKey{}).(string)
	return id
}

var (
	owners sync.Map // process id -> session id, while the command runs
	// starting is held to read from the start of a command until it is noted:
	// its program can ask something of the daemon before.
	starting sync.RWMutex
)

// Owner is the session that a running command was started for, "" when pid is
// no command of this process, or one of no session.
func Owner(pid int) string {
	starting.Lock() // waits for those that start now
	id, _ := owners.Load(pid)
	starting.Unlock()
	s, _ := id.(string)
	return s
}

// startOwned is Start for a command of the session in ctx; ended is for the
// command's end.
func startOwned(ctx context.Context, cmd *exec.Cmd) (over, ended func(), err error) {
	id := OwnerIn(ctx)
	if id == "" {
		over, err = Start(cmd)
		return over, func() {}, err
	}
	starting.RLock()
	defer starting.RUnlock()
	if over, err = Start(cmd); err != nil {
		return over, func() {}, err
	}
	pid := cmd.Process.Pid
	owners.Store(pid, id)
	return over, func() { owners.Delete(pid) }, nil
}
