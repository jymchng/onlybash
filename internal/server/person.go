package server

import (
	"context"
	"net"
	"net/http"
	"os"
	"sync/atomic"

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
	fromHidden  = api.FromHidden
	fromUnknown = "the program that sent this cannot be identified; is it on another computer?"
)

// notAPerson says why the request is not from a person's own terminal or
// script, "" when it is.
func notAPerson(r *http.Request) string {
	addr, _ := r.Context().Value(http.LocalAddrContextKey).(interface{ String() string })
	if addr == nil { // no connection: a test's recorder
		return ""
	}
	seen, _ := r.Context().Value(connOrigin{}).(*atomic.Pointer[string])
	if seen != nil {
		if why := seen.Load(); why != nil {
			return *why
		}
	}
	why := peerOrigin(r.RemoteAddr, addr.String(), os.Getpid())
	if seen != nil && why != fromUnknown && why != fromHidden { // that one may be known the next time
		seen.Store(&why)
	}
	return why
}

// connOrigin is the context key of a connection's answer: looking for it reads
// the open files of every process, and it stays the same for a connection.
type connOrigin struct{}

func rememberOrigin(ctx context.Context, conn net.Conn) context.Context {
	at := new(atomic.Pointer[string])
	if c, ok := conn.(*net.UnixConn); ok {
		// At once: the process that connected is still there now, and its
		// number is not another one's.
		who := speakerOf(c, os.Getpid())
		at.Store(&who.why)
		ctx = context.WithValue(ctx, speakerKey{}, who)
	}
	return context.WithValue(ctx, connOrigin{}, at)
}

// programSession is the session for which the daemon started the command whose
// program sent the request, "" when that cannot be seen.
func programSession(r *http.Request) string {
	if who, ok := r.Context().Value(speakerKey{}).(speaker); ok {
		return who.session
	}
	addr, _ := r.Context().Value(http.LocalAddrContextKey).(interface{ String() string })
	if addr == nil {
		return ""
	}
	return peerSession(r.RemoteAddr, addr.String(), os.Getpid())
}
