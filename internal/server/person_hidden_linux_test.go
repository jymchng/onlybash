package server

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// hidden asks url over a connection that no process is seen to have open.
func hidden(url string) (string, error) {
	conn, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		return "", err
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	raw, err := conn.(*net.TCPConn).SyscallConn()
	if err != nil {
		return "", err
	}
	// The daemon is to look only when nobody has it open.
	if _, err := io.WriteString(conn, "GET / HTTP/1.0\r\nX-Wait: 1\r\n\r\n"); err != nil {
		return "", err
	}
	if cerr := raw.Control(func(fd uintptr) { err = unix.Sendmsg(pair[0], []byte("x"), unix.UnixRights(int(fd)), nil, 0) }); cerr != nil || err != nil {
		return "", fmt.Errorf("%v %v", cerr, err)
	}
	_ = conn.Close()
	time.Sleep(1500 * time.Millisecond)
	oob := make([]byte, 64)
	_, n, _, _, err := unix.Recvmsg(pair[1], make([]byte, 1), oob, 0)
	if err != nil {
		return "", err
	}
	got, err := unix.ParseSocketControlMessage(oob[:n])
	if err != nil {
		return "", err
	}
	fds, err := unix.ParseUnixRights(&got[0])
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fds[0]), "conn")
	defer f.Close()
	all, err := io.ReadAll(f)
	_, body, _ := strings.Cut(string(all), "\r\n\r\n")
	return body, err
}

// programsBelow lists what anyBelow finds.
func programsBelow(self int) string {
	var list strings.Builder
	all, _ := filepath.Glob("/proc/[0-9]*")
	for _, dir := range all {
		pid, _ := strconv.Atoi(filepath.Base(dir))
		if pid == self || zombie(pid) || originOf(pid, self) != fromCommand {
			continue
		}
		args, _ := os.ReadFile(dir + "/cmdline")
		most, _ := hardLimit(pid)
		_, _ = fmt.Fprintf(&list, "  %d %.150q limit %d %v\n", pid, args, most, statOf(pid)[:2])
	}
	return list.String()
}

// noNamespace is the exit code of a test that could not get one.
const noNamespace = 77

// A program that hides its end of the connection is not taken for the person,
// and the person is known by the daemon's socket. The test runs itself: as the
// daemon, and as a program of it.
func TestHiddenProgram(t *testing.T) {
	again := func(part string, more ...string) *exec.Cmd {
		c := exec.Command(os.Args[0], "-test.run=^TestHiddenProgram$")
		c.Env = append(append(os.Environ(), "OB_TEST_HIDDEN="+part), more...)
		c.Stderr = os.Stderr
		return c
	}
	overSocket := func(path string) string {
		c, err := net.Dial("unix", path)
		if err != nil {
			return err.Error()
		}
		defer c.Close()
		_, _ = io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
		all, _ := io.ReadAll(c)
		_, body, _ := strings.Cut(string(all), "\r\n\r\n")
		return body
	}
	say := func(what, got string) { _, _ = fmt.Fprintf(os.Stdout, "%s=%q\n", what, got) }
	url, sock := os.Getenv("OB_TEST_URL"), os.Getenv("OB_TEST_SOCK")
	switch os.Getenv("OB_TEST_HIDDEN") {
	case "":
		// The commands of every OnlyBash on this computer count, those that the
		// tests of other packages run beside this one too. So it runs where no
		// other programs are to be seen.
		c := again("init")
		c.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNS,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}},
			AmbientCaps: []uintptr{unix.CAP_SYS_ADMIN},
		}
		c.Stderr = nil // to out
		out, err := c.CombinedOutput()
		if err == nil {
			return
		}
		if c.ProcessState != nil && c.ProcessState.ExitCode() != noNamespace {
			t.Fatalf("%v\n%s", err, out)
		}
		if os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") != "" {
			t.Fatalf("no namespace of its own: %v %s", err, out)
		}
		t.Logf("other programs on this computer count too: no namespace of its own: %v %s", err, out)
	case "init":
		if err := unix.Mount("proc", "/proc", "proc", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
			fmt.Println("/proc:", err)
			os.Exit(noNamespace)
		}
		_ = unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0) // nobody below needs it
		c := again("alone")
		c.Stdout = os.Stdout
		if err := c.Run(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case "daemon":
		// Programs of other daemons on this computer have a higher one.
		var l unix.Rlimit
		if err := unix.Getrlimit(unix.RLIMIT_MSGQUEUE, &l); err != nil {
			t.Fatal(err)
		}
		l.Max = min(l.Max, 819200) - 8192
		l.Cur = l.Max
		if err := unix.Setrlimit(unix.RLIMIT_MSGQUEUE, &l); err != nil {
			t.Fatal(err)
		}
		MarkDescendants()
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Wait") != "" {
				time.Sleep(500 * time.Millisecond)
			}
			why := notAPerson(r)
			if why == fromHidden { // on failure it is to be seen which one counted
				_, _ = fmt.Fprint(os.Stderr, "programs that count:\n"+programsBelow(os.Getpid()))
			}
			_, _ = io.WriteString(w, why)
		}))
		srv.Config.ConnContext = rememberOrigin
		srv.Start()
		defer srv.Close()
		own, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = srv.Config.Serve(own) }()
		p := again("program", "OB_TEST_URL="+srv.URL)
		p.Stdout = os.Stdout
		if err := p.Run(); err != nil {
			t.Fatal(err)
		}
		say("URL", srv.URL)
		in := bufio.NewReader(os.Stdin)
		_, _ = in.ReadString('\n')
		p = exec.Command("sleep", "60") // a program that has nothing to do with it
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
		say("RUNS", "")
		_, _ = in.ReadString('\n')
		_ = p.Process.Kill()
		_ = p.Wait()
		return
	case "program":
		got, err := hidden(url)
		say("HIDDEN", fmt.Sprint(got, err))
		say("SOCKET", overSocket(sock))
		return
	}
	dir, err := os.MkdirTemp("/tmp", "ob") // a short path
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock = filepath.Join(dir, "s")
	d := again("daemon", "OB_TEST_SOCK="+sock)
	in, err := d.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := d.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = d.Wait() }()
	said := bufio.NewScanner(out)
	next := func(what string) (got string) {
		t.Helper()
		for said.Scan() {
			if rest, ok := strings.CutPrefix(said.Text(), what+"="); ok {
				_, _ = fmt.Sscanf(rest, "%q", &got)
				return got
			}
		}
		t.Fatalf("the daemon did not say %s", what)
		return ""
	}
	if got := next("HIDDEN"); got != fromHidden+"<nil>" {
		t.Errorf("a program that hides: %q", got)
	}
	if got := next("SOCKET"); got != fromCommand {
		t.Errorf("a program at the socket: %q", got)
	}
	url = next("URL")
	if got, err := hidden(url); err != nil || got != fromUnknown {
		t.Errorf("nobody seen, as with a tunnel, and no program runs: %q %v", got, err)
	}
	_, _ = io.WriteString(in, "\n")
	next("RUNS")
	if got, err := hidden(url); err != nil || got != fromHidden {
		t.Errorf("nobody seen, and a program runs: %q %v", got, err)
	}
	if got := overSocket(sock); got != "" {
		t.Errorf("the person at the socket: %q", got)
	}
}

// At the daemon's socket counts who connected: not the process that has the
// connection now, and nobody when that one had ended before.
func TestSocketRemembersWhoConnected(t *testing.T) {
	if path := os.Getenv("OB_TEST_CONNECT"); path != "" {
		c, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := c.(*net.UnixConn).File()
		if err != nil {
			t.Fatal(err)
		}
		next := exec.Command("sleep", "20")
		next.ExtraFiles = []*os.File{f}
		if err := next.Start(); err != nil {
			t.Fatal(err)
		}
		_, _ = fmt.Fprintf(os.Stdout, "PID=%d\n", next.Process.Pid)
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	dir, err := os.MkdirTemp("/tmp", "ob")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, ended := range []bool{false, true} {
		c := exec.Command(os.Args[0], "-test.run=^TestSocketRemembersWhoConnected$")
		c.Env = append(os.Environ(), "OB_TEST_CONNECT="+filepath.Join(dir, "s"))
		in, err := c.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		said, holds := bufio.NewScanner(out), 0
		for holds == 0 && said.Scan() {
			_, _ = fmt.Sscanf(said.Text(), "PID=%d", &holds)
		}
		want := fromCommand
		if ended {
			want = fromHidden
			_ = in.Close()
			_ = c.Wait()
		}
		conn, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if got := speakerOf(conn.(*net.UnixConn), os.Getpid()).why; got != want {
			t.Errorf("who connected has ended %v: %q", ended, got)
		}
		_ = conn.Close()
		_ = in.Close()
		_ = c.Wait()
		if p, err := os.FindProcess(holds); err == nil && holds > 0 {
			_ = p.Kill()
		}
	}
}
