package server

import (
	"context"
	"net"
	"net/http"
	"os"
	"sync"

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
	look := func() string { return peerOrigin(r.RemoteAddr, addr.String(), os.Getpid()) }
	if c, _ := r.Context().Value(connOriginKey{}).(*connOrigin); c != nil {
		return c.get(look)
	}
	return look()
}

// connOrigin is what was found out about the program at the other end of one
// connection. Finding it reads what every process has open, 20 ms of processor
// time on a busy computer, and a terminal sends all its requests over a few
// connections. The program at the end of one stays the same.
type connOrigin struct {
	mu    sync.Mutex
	known bool
	why   string
}

type connOriginKey struct{}

// withConnOrigin is the http.Server's ConnContext.
func withConnOrigin(ctx context.Context, _ net.Conn) context.Context {
	return context.WithValue(ctx, connOriginKey{}, &connOrigin{})
}

func (c *connOrigin) get(look func() string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.known {
		c.why = look()
		c.known = c.why != fromUnknown // it may be seen the next time
	}
	return c.why
}
