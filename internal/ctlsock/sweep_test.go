//go:build unix

package ctlsock

import (
	"context"
	"net"
	"os"
	"testing"
	"time"
)

func TestSweepLeavesLiveSockets(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ob-sweep-") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("ONLYBASH_SOCKET_DIR", dir)
	l, err := Listen("ses_live", func(context.Context, string, Request) Response { return Response{} }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dead, err := net.Listen("unix", PathFor("ses_dead"))
	if err != nil {
		t.Fatal(err)
	}
	dead.(*net.UnixListener).SetUnlinkOnClose(false) // as when its process is killed
	_ = dead.Close()
	if n := Sweep(time.Now()); n != 0 {
		t.Errorf("%d removed that are new", n)
	}
	if n := Sweep(time.Now().Add(2 * time.Hour)); n != 1 {
		t.Errorf("removed %d", n)
	}
	if _, err := os.Lstat(PathFor("ses_live")); err != nil {
		t.Error("the live one is gone")
	}
}
