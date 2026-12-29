package core

// What a program sends that a command, a hook or an MCP server of OnlyBash
// started is not the person's word.

const (
	// MetaFromProgram ("true") marks the task of a prompt that such a program
	// sent. The server sets it; a client's own value is dropped.
	MetaFromProgram = "from_program"

	// MetaSpawnedBy and MetaSpawnedByHost mark the first turn of a session that
	// an agent started, here or on another computer.
	MetaSpawnedBy     = "spawned_by_session"
	MetaSpawnedByHost = "spawned_by_host"

	// ProgramHeader is set in a request by a client that knows it is such a
	// program, and by a daemon that passes one's request on to another
	// computer. It only takes authority away.
	ProgramHeader = "X-OnlyBash-Program"
)
