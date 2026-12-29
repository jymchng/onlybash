package server

import (
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
)

var remoteID = lazyregexp.New(`^[A-Za-z0-9_-]{1,100}$`)

// isRemoteID reports whether a host's text is an id. Those of turns are kept
// in the record of the session and in its notices.
func isRemoteID(s string) bool { return remoteID.MatchString(s) }

// boundSpawned bounds what a host says of the session that it started: all of
// it is kept here and shown to the model.
func boundSpawned(res *runtime.SpawnResult) {
	res.Name, res.ProjectDir, res.Worktree = capText(res.Name, 200), capText(res.ProjectDir, 4096), capText(res.Worktree, 4096)
	if !isRemoteID(res.TaskID) {
		res.TaskID = ""
	}
}
