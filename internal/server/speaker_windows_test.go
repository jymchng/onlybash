package server

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// Windows says which process connected to a control socket.
func TestPeerPIDOfASocket(t *testing.T) {
	dir := shortDir(t) // not made yet, and in a folder that is not there Windows cannot listen
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "a.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	c, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	at, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = at.Close() }()
	if pid := peerPID(at.(*net.UnixConn)); int(pid) != os.Getpid() {
		t.Errorf("process %d, want %d", pid, os.Getpid())
	}
}
