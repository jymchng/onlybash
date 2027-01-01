package core

// What a program sends that a command, a hook or an MCP server of OnlyBash
// started is not the person's word.

const (
	// MetaFromProgram ("true") marks the task of a prompt that such a program
	// sent. The server sets it; a client's own value is dropped.
	MetaFromProgram = "from_program"

	// MetaSpeaksAtMost is on what an agent or its program sent to a
	// conversation: that agent's permission mode. A conversation in which no
	// person wrote speaks to others in no looser one. The server sets it.
	MetaSpeaksAtMost = "speaks_at_most"

	// MetaProgramOf goes with MetaFromProgram: the conversation whose command
	// started the program, "" when that is not known. The server sets it.
	MetaProgramOf = "program_of"

	// MetaLeftOut are the flags, a line each, that such a prompt came with and
	// that were left out (client.TaskRef.LeftOut). The server sets it.
	MetaLeftOut = "left_out"

	// MetaSkillsGrantNothing ("true") is on a turn that such a program asked for
	// in a conversation that it did not begin, and on what follows from it: the
	// allowed-tools of a skill allow nothing there. The server sets it.
	MetaSkillsGrantNothing = "skills_grant_nothing"

	// MetaSpawnedBy and MetaSpawnedByHost mark the first turn of a session that
	// an agent started, here or on another computer.
	MetaSpawnedBy     = "spawned_by_session"
	MetaSpawnedByHost = "spawned_by_host"

	// ProgramHeader is set in a request by a client that knows it is such a
	// program, and by a daemon that passes one's request on to another
	// computer, which then gives the mode of that program's conversation. It
	// only takes authority away.
	ProgramHeader = "X-OnlyBash-Program"
)
