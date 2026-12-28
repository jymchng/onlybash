package server

import "github.com/jymchng/onlybash/internal/core"

// BrowserTurn is what a turn started from the browser UI runs with: the agent,
// flags and metadata of the conversation's newest turn that a client started,
// except what was about that turn's prompt. tasks are the conversation's turns,
// oldest first. ok is false when it has none to go on from.
func BrowserTurn(tasks []*core.Task) (agentID string, exec core.ExecutionConfig, meta map[string]string, ok bool) {
	last := clientTask(tasks)
	if last == nil || last.Metadata["no_session_persistence"] == "true" {
		return "", exec, nil, false
	}
	meta = NextTurnMetadata(last)
	delete(meta, "skip_critical_rm") // said for what a person watches in the terminal
	meta[InteractiveKey] = "true"    // somebody is there to be asked
	meta[core.MetaBrowser] = "true"
	return last.AgentID, last.Execution, meta, true
}
