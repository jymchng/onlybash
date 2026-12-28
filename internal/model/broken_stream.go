package model

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// brokenStream is a response stream that ended before the answer did. The
// request is sent again (ErrTransient).
type brokenStream struct{ cause error }

// brokenOff makes one; cause is nil when the server ended the stream in good
// order.
func brokenOff(cause error) error { return &brokenStream{cause} }

func (e *brokenStream) Error() string {
	why := "the server ended it before it was whole"
	if e.cause != nil {
		switch why = rootCause(e.cause); {
		case errors.Is(e.cause, net.ErrClosed), strings.HasSuffix(why, "response body closed"), strings.HasSuffix(why, "read on closed response body"):
			// Closed by us, as a stream that is too silent is.
			why = "nothing came for " + streamIdleTimeout.String()
		case errors.Is(e.cause, io.ErrUnexpectedEOF):
			why = "the connection was closed"
		}
	}
	return "the provider's answer broke off: " + why
}

func (e *brokenStream) Unwrap() []error {
	if e.cause == nil {
		return []error{ErrTransient}
	}
	return []error{ErrTransient, e.cause}
}

// brokeOffProblem says for a person that an answer broke off each of the n
// times it was asked for. Another error is returned as it is.
func brokeOffProblem(err error, n int) error {
	var broken *brokenStream
	if !errors.As(err, &broken) {
		return err
	}
	what := "T" + strings.TrimPrefix(broken.Error(), "t")
	if n > 1 {
		what += fmt.Sprintf(" (%d tries)", n)
	}
	return &Problem{What: what, Do: "Check the network, or pick another model with /model.", cause: err}
}

// idleReader puts off idle, which ends a silent stream, at each read.
type idleReader struct {
	io.Reader
	idle *time.Timer
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.idle.Reset(streamIdleTimeout)
	}
	return n, err
}
