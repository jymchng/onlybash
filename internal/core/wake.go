package core

// Turns the daemon starts so an idle session hears of its background work
// (PRD-065). The task notification itself is added by the run.
const (
	// MetaWake marks a wake task; its value is one of the Wake kinds. Only
	// the daemon sets it: a client's own value is dropped.
	MetaWake = "wake"

	// MetaLate marks the turn of a prompt whose terminal left before a turn
	// read it: the daemon started it, with the person's words.
	MetaLate = "late_message"

	// MetaMessageID is the id of the message that started the turn, when no
	// turn had read it: the same message sent again does not start another.
	MetaMessageID = "message_id"

	WakeShell  = "shell"  // a background command ended
	WakeOutput = "output" // a background command printed a line it watches for
	WakeAgent  = "agent"  // a background agent finished
	// WakeSession: a session this one started or wrote to ended a turn, or
	// one on another machine wrote.
	WakeSession = "session"
)

// Inputs of wake tasks. Clients draw no prompt line for them, and the server
// recognises the first two from clients that still submit wakes themselves.
const (
	WakeAgentInput   = "(A background agent finished; see the task notification above.)"
	WakeShellInput   = "(A background command ended; see the task notification above.)"
	WakeSessionInput = "(Another session has news; see the task notification above.)"
	WakeOutputInput  = "(A background command reported output; see the task notification above.)"
)

// WakeInput is the input of a wake of the given kind.
func WakeInput(kind string) string {
	switch kind {
	case WakeAgent:
		return WakeAgentInput
	case WakeSession:
		return WakeSessionInput
	case WakeOutput:
		return WakeOutputInput
	}
	return WakeShellInput
}

// IsWakeInput reports whether text is a wake's input, not something a person
// typed.
func IsWakeInput(text string) bool {
	return text == WakeAgentInput || text == WakeShellInput || text == WakeOutputInput || text == WakeSessionInput
}
