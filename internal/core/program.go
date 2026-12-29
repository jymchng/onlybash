package core

// What a program sends that a command, a hook or an MCP server of OnlyBash
// started is not the person's word.

const (
	// MetaFromProgram ("true") marks the task of a prompt that such a program
	// sent. The server sets it; a client's own value is dropped.
	MetaFromProgram = "from_program"

	// ProgramHeader is set in a request by a client that knows it is such a
	// program, and by a daemon that passes one's request on to another
	// computer. It only takes authority away.
	ProgramHeader = "X-OnlyBash-Program"
)
