package server

import (
	"net/http"
	"os"

	"github.com/jymchng/onlybash/internal/api"
)

// What starts programs from --settings (hooks, env) is taken from a person
// only, and only a person's words authorize something. The daemon does not ask
// the client who it is: where it can, it looks which process holds the other
// end of the connection, and whether a command, a hook or an MCP server started
// that process. A client that says it is such a program is believed
// (core.ProgramHeader).

const (
	fromCommand = api.FromCommand
	fromUnknown = "the program that sent this cannot be identified; is it on another computer?"
)

// notAPerson says why the request is not from a person's own terminal or
// script, "" when it is.
func notAPerson(r *http.Request) string {
	addr, _ := r.Context().Value(http.LocalAddrContextKey).(interface{ String() string })
	if addr == nil { // no connection: a test's recorder
		return ""
	}
	return peerOrigin(r.RemoteAddr, addr.String(), os.Getpid())
}
