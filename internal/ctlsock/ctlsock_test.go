package ctlsock

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// shortDir keeps socket paths under the ~104-byte limit.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "obs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	t.Setenv("ONLYBASH_SOCKET_DIR", d+"/s")
	return d + "/s"
}

func TestListenCallAndPlainLine(t *testing.T) {
	dir := shortDir(t)
	var got []Request
	l, err := Listen("ses_a", func(_ context.Context, id string, req Request) Response {
		got = append(got, req)
		return Response{OK: true, SessionID: id, Status: "started"}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		t.Fatalf("socket dir mode = %v, %v", fi.Mode().Perm(), err)
	}
	if fi, err := os.Stat(l.Path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %v, %v", fi.Mode().Perm(), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := Call(ctx, l.Path, Request{Op: "send", Message: "hi", From: "codex"})
	if err != nil || resp.SessionID != "ses_a" || resp.Status != "started" {
		t.Fatalf("Call = %+v, %v", resp, err)
	}
	// A plain text line is a message; several requests share a connection.
	c, err := net.Dial("unix", l.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte("hello there\n{\"op\":\"ping\"}\n"))
	sc := bufio.NewScanner(c)
	for i := 0; i < 2; i++ {
		if !sc.Scan() {
			t.Fatalf("response %d missing", i)
		}
	}
	if len(got) != 3 || got[1].Op != "send" || got[1].Message != "hello there" || got[2].Op != "ping" {
		t.Fatalf("requests = %+v", got)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(l.Path); !os.IsNotExist(err) {
		t.Fatal("socket file left after Close")
	}
}

func TestListenReplacesStaleSocketButNotLiveOne(t *testing.T) {
	shortDir(t)
	h := func(context.Context, string, Request) Response { return Response{OK: true} }
	if _, err := EnsureDir(); err != nil {
		t.Fatal(err)
	}
	// A stale file (no process behind it) is replaced.
	if err := os.WriteFile(PathFor("ses_b"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Listen("ses_b", h, nil)
	if err != nil {
		t.Fatalf("stale socket not replaced: %v", err)
	}
	defer l.Close()
	if _, err := Listen("ses_b", h, nil); err == nil || !strings.Contains(err.Error(), "already served") {
		t.Fatalf("second Listen = %v, want already served", err)
	}
}

func TestParseAddress(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.sock")
	for in, want := range map[string]string{"uds:" + p: p, p: p, "ses_1": "", "uds:rel.sock": ""} {
		got, ok := ParseAddress(in)
		if got != want || ok != (want != "") {
			t.Fatalf("ParseAddress(%q) = %q, %v", in, got, ok)
		}
	}
}

// A socket path has a limit: with a long temporary folder the sockets are
// elsewhere, on Windows, too, where they were not made at all.
func TestSocketDir(t *testing.T) {
	long := filepath.Join("C:", strings.Repeat("d", 70), "Temp")
	for _, c := range []struct {
		temp, short string
		uid         int
		want        string
	}{
		{"/tmp", "/tmp", 1000, filepath.Join("/tmp", "onlybash-socks-1000")},
		{long, "/tmp", 1000, filepath.Join("/tmp", "onlybash-socks-1000")},
		{"Temp", "home", -1, filepath.Join("Temp", "onlybash-socks--1")},
		{long, "home", -1, filepath.Join("home", ".obs")},
		{long, long + "/longer/than/that/one/is/already", -1, filepath.Join(long, "onlybash-socks--1")},
	} {
		if got := socketDir(c.temp, c.short, c.uid); got != c.want {
			t.Errorf("%s: %s, want %s", c.temp, got, c.want)
		}
	}
}
