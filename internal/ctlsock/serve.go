package ctlsock

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"

	"github.com/jymchng/onlybash/internal/errs"
)

// Handler answers the requests that reach one session's socket.
type Handler func(ctx context.Context, sessionID string, req Request) Response

// Seen adds to the context of a connection's requests what is known about who
// connected. It runs once, before the first request is read.
type Seen func(ctx context.Context, conn net.Conn) context.Context

// Listener is one session's open socket.
type Listener struct {
	SessionID string
	Path      string
	ln        net.Listener
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	stop      sync.Once
	stopped   error
}

// Listen opens the socket of sessionID and serves it with h until Close;
// seen can be nil.
// A socket file left by a process that is gone is replaced; a live one
// (another daemon serving the session) is an error.
func Listen(sessionID string, h Handler, seen Seen) (*Listener, error) {
	if _, err := EnsureDir(); err != nil {
		return nil, err
	}
	path := PathFor(sessionID)
	if _, err := os.Lstat(path); err == nil {
		if c, derr := net.Dial("unix", path); derr == nil {
			_ = c.Close()
			return nil, errs.Errorf("%s is already served by another process", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	if ul, ok := ln.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(true)
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &Listener{SessionID: sessionID, Path: path, ln: ln, cancel: cancel}
	l.wg.Add(1)
	go l.accept(ctx, h, seen)
	return l, nil
}

func (l *Listener) accept(ctx context.Context, h Handler, seen Seen) {
	defer l.wg.Done()
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return
			}
			continue
		}
		if !samePeer(conn) {
			_ = writeResponse(conn, Response{Error: "refused: the connecting process belongs to another user"})
			_ = conn.Close()
			continue
		}
		l.wg.Add(1)
		go func() {
			defer l.wg.Done()
			ctx := ctx
			if seen != nil {
				ctx = seen(ctx, conn)
			}
			l.serve(ctx, conn, h)
		}()
	}
}

func (l *Listener) serve(ctx context.Context, conn net.Conn, h Handler) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), MaxLine)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		resp := h(ctx, l.SessionID, ParseRequest(sc.Bytes()))
		if err := writeResponse(conn, resp); err != nil {
			return
		}
	}
}

func writeResponse(conn net.Conn, resp Response) error {
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = conn.Write(append(b, '\n'))
	return err
}

// Close stops serving and removes the socket file.
func (l *Listener) Close() error {
	err := l.Stop()
	l.wg.Wait()
	return err
}

// Stop is Close without waiting for the requests in progress. The path is free
// for another Listen when it returns.
func (l *Listener) Stop() error {
	l.stop.Do(func() {
		l.cancel()
		l.stopped = l.ln.Close()
		_ = os.Remove(l.Path)
	})
	return l.stopped
}
