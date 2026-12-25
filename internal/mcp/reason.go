package mcp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
)

// reasonedError keeps what reason said of an error that was reworded.
type reasonedError struct {
	error
	why string
}

func (e reasonedError) Unwrap() error { return e.error }

// reason says why a server is not there, for the model. An error can carry
// text of the server or of its program; none of that is in it.
func reason(err error) string {
	var said reasonedError
	var no refusedError
	var refusal *rpcError
	var http passingError
	switch {
	case errors.As(err, &said):
		return said.why
	case errors.Is(err, context.DeadlineExceeded):
		return "it did not start in time"
	case errors.Is(err, ErrSignInAgain) || errors.As(err, &no):
		return "it needs a sign-in, which only the user can do"
	case errors.As(err, &refusal):
		return fmt.Sprintf("it answered with the MCP error %d", refusal.Code)
	case errors.As(err, &http) && http.status > 0:
		return fmt.Sprintf("it answered with HTTP status %d", http.status)
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist):
		return "its command was not found"
	}
	return "it could not be started or reached"
}
