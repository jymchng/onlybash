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

// keptTurn is the turn whose flags a conversation keeps. One of `onlybash -p`,
// and one that a program sent, has flags for itself: it counts only where there
// is no other. given is false for one that nobody gave flags, such as a message.
func keptTurn(session string, tasks []*core.Task) (turn *core.Task, given bool) {
	own := slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool { return t.SessionID != session || t.ParentTaskID != "" })
	sort.SliceStable(own, func(i, j int) bool { return own[i].CreatedAt.Before(own[j].CreatedAt) })
	if len(own) == 0 {
		return nil, false
	}
	answered := slices.DeleteFunc(slices.Clone(own), func(t *core.Task) bool {
		return t.Metadata[InteractiveKey] != "true" || t.Metadata["await_background_agents"] == "true" || t.Metadata[core.MetaFromProgram] != ""
	})
	// Those of a terminal that only visits hold for its own prompts.
	if t := clientTask(slices.DeleteFunc(slices.Clone(answered), func(t *core.Task) bool { return t.Metadata[core.MetaNarrowed] != "" })); t != nil {
		return t, true
	}
	if t := clientTask(answered); t != nil {
		return t, true
	}
	if t := clientTask(own); t != nil {
		return t, true
	}
	return own[len(own)-1], false
}

// sessionsTurn is clientTask without the prompts of a terminal that only visits
// (core.MetaNarrowed), where there is another: what reaches the session from
// elsewhere does not go by that terminal's flags. What follows on such a prompt
// (a wake, a turn of the goal) does, and uses clientTask.
func sessionsTurn(tasks []*core.Task) *core.Task {
	if t := clientTask(slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool { return t.Metadata[core.MetaNarrowed] != "" })); t != nil {
		return t
	}
	return clientTask(tasks)
}

// KeptEffort is the effort that an open conversation goes on with: that of the
// newest prompt a person sent there, "" when it named none.
func KeptEffort(s *core.Session, tasks []*core.Task) (level string, ultracode bool) {
	own := slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool {
		return t.SessionID != s.ID || t.ParentTaskID != "" || t.Metadata[InteractiveKey] != "true" || t.Metadata[core.MetaFromProgram] != ""
	})
	sort.SliceStable(own, func(i, j int) bool { return own[i].CreatedAt.Before(own[j].CreatedAt) })
	t := clientTask(own)
	if t == nil {
		return "", false
	}
	return t.Metadata["effort"], t.Metadata[runtime.UltracodeKey] == "true"
}
