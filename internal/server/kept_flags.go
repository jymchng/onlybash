package server

import (
	"slices"
	"sort"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// KeptFlags are the flags that a conversation goes on with when a terminal
// opens it again and it keeps them, as the metadata of a prompt has them: those
// of its newest turn that a person started and could answer, and what a
// terminal that has opened it since leaves out as well. tasks are its turns.
func KeptFlags(s *core.Session, tasks []*core.Task) (map[string]string, error) {
	last, given := keptTurn(s.ID, tasks)
	flags := map[string]string{}
	if last != nil {
		flags = NextTurnMetadata(last)
		if s.SpawnedBy == nil {
			// Of the agent's file and of the folder: they are found again.
			for _, k := range []string{runtime.AgentToolsKey, sandboxDirsKey} {
				delete(flags, k)
			}
		}
	}
	delete(flags, runtime.SkipCriticalRmKey)
	if !given {
		last = nil // a message or a schedule takes back nothing
	}
	if openedSince(s, last) {
		if err := stricter(flags, s.Opened.Metadata); err != nil {
			return nil, err
		}
	}
	return flags, nil
}

// StricterFlags is flags, less what also does not allow. Neither is changed.
func StricterFlags(flags, also map[string]string) (map[string]string, error) {
	out := NextTurnMetadata(&core.Task{Metadata: flags})
	return out, stricter(out, also)
}

// ownTurns are the turns of a conversation itself, oldest first.
func ownTurns(session string, tasks []*core.Task) []*core.Task {
	own := slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool { return t.SessionID != session || t.ParentTaskID != "" })
	sort.SliceStable(own, func(i, j int) bool { return own[i].CreatedAt.Before(own[j].CreatedAt) })
	return own
}

// keptTurn is the turn whose flags a conversation keeps. One of `onlybash -p`
// has flags for itself: it counts only where it began the conversation and no
// other has flags. One that a program sent counts only where there is no other.
// given is false for one that nobody gave flags, such as a message.
func keptTurn(session string, tasks []*core.Task) (turn *core.Task, given bool) {
	own := withoutPrintRuns(ownTurns(session, tasks))
	if len(own) == 0 {
		return nil, false
	}
	answered := slices.DeleteFunc(slices.Clone(own), func(t *core.Task) bool {
		return t.Metadata[InteractiveKey] != "true" || t.Metadata["await_background_agents"] == "true" || t.Metadata[core.MetaFromProgram] != ""
	})
	if t := clientTask(answered); t != nil {
		return t, true
	}
	if t := clientTask(own); t != nil {
		return t, true
	}
	return own[len(own)-1], false
}
