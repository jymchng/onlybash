package model

import (
	"encoding/json"
	"strings"
)

// StopMaxTokens is the StopReason of a reply the output limit ended, with or
// without tool calls. Its last call may have incomplete arguments.
const StopMaxTokens = "max_tokens"

// IsObject reports whether s is one JSON object.
func IsObject(s string) bool {
	return strings.HasPrefix(strings.TrimLeft(s, " \t\r\n"), "{") && json.Valid([]byte(s))
}

// objectArguments is a call's arguments as sent back to a provider: the same
// string when it is a JSON object, else {}. A server that parses the history
// would refuse every later request over one malformed call; the transcript
// keeps what the model wrote.
//
//go:noinline
func objectArguments(s string) string {
	if IsObject(s) {
		return s
	}
	return "{}"
}
