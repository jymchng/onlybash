package server

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// Windows says which process connected to a control socket.
func TestPeerPIDOfASocket(t *testing.T) {
	ln, err := net.Listen("unix", filepath.Join(shortDir(t), "a.sock"))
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
