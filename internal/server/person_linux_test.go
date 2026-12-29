package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
)

// The daemon finds out by itself who is connected: a program that it started,
// however it calls itself, or another one.
func TestPeerOrigin(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash opens the connection")
	}
	var mu sync.Mutex // the server answers beside the test
	self, got := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got = peerOrigin(r.RemoteAddr, r.Context().Value(http.LocalAddrContextKey).(interface{ String() string }).String(), self)
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	const nobody = 1 << 30
	call := `exec 3<>/dev/tcp/127.0.0.1/` + port + `; printf 'GET / HTTP/1.0\r\n\r\n' >&3; cat <&3 >/dev/null`
	for name, c := range map[string]struct {
		self   int
		env    []string
		script string
		want   string
	}{
		"a person's":        {self: nobody, script: call},
		"a command's":       {self: os.Getpid(), script: call, want: fromCommand},
		"a command's child": {self: os.Getpid(), script: "bash -c \"$CALL\"; :", want: fromCommand},
		"cut loose":         {self: nobody, env: []string{sandbox.InCommand + "=1"}, script: call, want: fromCommand},
	} {
		mu.Lock()
		self, got = c.self, "not asked"
		mu.Unlock()
		cmd := exec.Command(bash, "-c", c.script)
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "CALL=" + call}, c.env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		mu.Lock()
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		mu.Unlock()
	}
	if got := peerOrigin("127.0.0.1:1", "127.0.0.1:2", nobody); got != fromHidden {
		t.Errorf("no such connection: %q", got)
	}
}

// A daemon that another one started keeps the limit it has.
func TestMarkedLimits(t *testing.T) {
	for most, want := range map[uint64]bool{819200: false, 819199: true, 1<<64 - 1: false, 1<<64 - 2: true, 1<<64 - 3: false} {
		if got := startedby.LimitOfDaemon(most); got != want {
			t.Errorf("%d: %v", most, got)
		}
	}
}

// The search runs for each connection on computers with thousands of open
// files: it must not allocate for each of them.
func TestSocketOwnerIsCheap(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	conn, err := net.Dial("tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	for range 300 {
		f, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
	}
	socketOwner := func(client, server string) int {
		link, _ := socketOf(client, server)
		pid, _ := holder(link)
		return pid
	}
	if pid := socketOwner(conn.LocalAddr().String(), ln.Addr().String()); pid != os.Getpid() {
		t.Fatalf("owner %d, want %d", pid, os.Getpid())
	}
	procs, _ := filepath.Glob("/proc/[0-9]*")
	most := float64(200 + 4*len(procs))
	if n := testing.AllocsPerRun(3, func() { socketOwner(conn.LocalAddr().String(), ln.Addr().String()) }); n > most {
		t.Errorf("%.0f allocations with %d processes, more than %.0f", n, len(procs), most)
	}
}
