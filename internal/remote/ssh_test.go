package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/remote/sshtest"
)

func TestMain(m *testing.M) {
	sshtest.MaybeServe()
	os.Exit(m.Run())
}

const fakeOnlybash = `#!/bin/sh
case "$1 $2" in
"version --json") echo '{"version":"v9.9.9","api_version":'"${OB_FAKE_API:-1}"'}' ;;
"daemon ensure") echo ensure >> "$HOME/ensure.log"; echo '{"url":"'"$OB_FAKE_URL"'","version":"v9.9.9","pid":4242,"socket":"'"$OB_FAKE_SOCKET"'"}' ;;
"daemon key") echo "$OB_FAKE_KEY" ;;
*) echo "unknown $*" >&2; exit 2 ;;
esac
`

type sshFixture struct {
	reg        *Registry
	hosts      map[string]config.RemoteHost
	log        string
	remoteHome string
	authDir    string
	key        string
	requests   atomic.Int64
}

func newSSHFixture(t *testing.T) *sshFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows' ssh has no Unix-socket tunnels or shared connections")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	stub, err := sshtest.Write(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OB_STUB_EXE", exe)
	t.Cleanup(SetSSHCommand(stub))

	f := &sshFixture{log: filepath.Join(dir, "ssh.log"), remoteHome: filepath.Join(dir, "remote"), authDir: filepath.Join(dir, "home"), key: "ctl-key-0123456789abcdef"}
	if err := os.MkdirAll(filepath.Join(f.remoteHome, ".local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.installFake(t)
	// The remote daemon: answers only with its control key.
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+f.key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "v9.9.9", "api_version": 1, "machine_id": "gpu-box",
			"capabilities": []string{"sessions", "spawn", "events.stream"}})
	}))
	t.Cleanup(daemon.Close)
	t.Setenv("OB_STUB_LOG", f.log)
	t.Setenv("OB_STUB_REMOTE_HOME", f.remoteHome)
	t.Setenv("OB_FAKE_URL", daemon.URL)
	t.Setenv("OB_FAKE_KEY", f.key)
	t.Setenv("OB_STUB_FAIL", "")
	t.Setenv("OB_FAKE_API", "1")
	f.hosts = map[string]config.RemoteHost{"gpu": {SSH: "me@gpu", SSHOptions: []string{"Port=2222"}, AllowSpawn: true}}
	f.reg = New(func() (map[string]config.RemoteHost, error) { return f.hosts, nil }, f.authDir)
	t.Cleanup(f.reg.Close)
	return f
}

func (f *sshFixture) installFake(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.remoteHome, ".local", "bin", "onlybash"), []byte(fakeOnlybash), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (f *sshFixture) sshLog() string {
	b, _ := os.ReadFile(f.log)
	return string(b)
}

func (f *sshFixture) ensures() int {
	b, _ := os.ReadFile(filepath.Join(f.remoteHome, "ensure.log"))
	return strings.Count(string(b), "ensure")
}

func TestSSHBootstrapStartsRemoteDaemon(t *testing.T) {
	f := newSSHFixture(t)
	ctx := context.Background()
	steps, chk := f.reg.Diagnose(ctx, "gpu")
	if !chk.Usable() || chk.MachineID != "gpu-box" {
		t.Fatalf("check: %+v steps %+v", chk, steps)
	}
	var names []string
	for _, s := range steps {
		if !s.OK {
			t.Fatalf("step failed: %+v", s)
		}
		names = append(names, s.Name)
		if strings.Contains(s.Detail, f.key) {
			t.Fatalf("key in step %+v", s)
		}
	}
	if got := strings.Join(names, ","); got != "ssh,onlybash,daemon,key,tunnel,handshake" {
		t.Fatalf("steps %s", got)
	}
	log := f.sshLog()
	for _, want := range []string{"BatchMode=yes", "ControlMaster=auto", "ControlPersist=10m", "Port=2222", "me@gpu", "-N -L"} {
		if !strings.Contains(log, want) {
			t.Errorf("ssh args miss %q:\n%s", want, log)
		}
	}
	// The API, through the tunnel, with the key as the token.
	c, err := f.reg.Client("gpu")
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.RuntimeInfo(ctx)
	if err != nil || info.MachineID != "gpu-box" {
		t.Fatalf("runtime info over the tunnel: %+v %v", info, err)
	}
	if tok, src, _ := f.reg.Token("gpu"); tok != f.key || src != "ssh" {
		t.Fatalf("token source %q", src)
	}
	tr, err := f.reg.HTTPTransport(context.Background(), "gpu")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", sshBaseURL+"/v1/runtime/info", nil)
	req.Header.Set("Authorization", "Bearer "+f.key)
	resp, err := tr.RoundTrip(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("proxy transport: %v %v", resp, err)
	}
	resp.Body.Close()
	// A second check reuses the tunnel: one daemon ensure.
	if !f.reg.Check(ctx, "gpu", true).Usable() || f.ensures() != 1 {
		t.Fatalf("ensures %d", f.ensures())
	}
	if fi, err := os.Stat(filepath.Join(f.authDir, "ssh")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("ssh dir: %v %v", fi, err)
	}
}

func TestControlKeyNeverWritten(t *testing.T) {
	f := newSSHFixture(t)
	if !f.reg.Check(context.Background(), "gpu", true).Usable() {
		t.Fatal("not usable")
	}
	_ = filepath.Walk(f.authDir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || fi.Mode()&os.ModeSocket != 0 {
			return nil
		}
		if b, _ := os.ReadFile(p); strings.Contains(string(b), f.key) {
			t.Errorf("control key written to %s", p)
		}
		return nil
	})
	if strings.Contains(f.sshLog(), f.key) {
		t.Error("control key on an ssh command line")
	}
}

func TestSSHBootstrapRefusesOldVersion(t *testing.T) {
	f := newSSHFixture(t)
	t.Setenv("OB_FAKE_API", "0")
	chk := f.reg.Check(context.Background(), "gpu", true)
	if chk.Usable() || !strings.Contains(chk.Reason, "too old") || !strings.Contains(chk.Reason, "install.sh") {
		t.Fatalf("check: %+v", chk)
	}
	if f.ensures() != 0 {
		t.Fatal("daemon started on an incompatible host")
	}
}

func TestSSHInstallOnlyWhenAllowed(t *testing.T) {
	f := newSSHFixture(t)
	_ = os.Remove(filepath.Join(f.remoteHome, ".local", "bin", "onlybash"))
	ctx := context.Background()
	chk := f.reg.Check(ctx, "gpu", true)
	if chk.Usable() || !strings.Contains(chk.Reason, "not installed") || !strings.Contains(chk.Reason, "install to true") {
		t.Fatalf("no install: %+v", chk)
	}
	// Allowed, but a development build has no release to pin.
	h := f.hosts["gpu"]
	h.Install = true
	f.hosts["gpu"] = h
	f.reg.Version = "dev"
	if chk := f.reg.Check(ctx, "gpu", true); chk.Usable() || !strings.Contains(chk.Reason, "development build") {
		t.Fatalf("dev build: %+v", chk)
	}
	// Allowed with a release: the installer runs, pinned to it.
	marker := filepath.Join(f.remoteHome, "installed-version")
	oldInstall := installScript
	installScript = func(v string) string {
		return "echo " + shQuote(v) + " > " + shQuote(marker) + " && cat > \"$HOME/.local/bin/onlybash\" <<'EOS'\n" + fakeOnlybash + "EOS\nchmod +x \"$HOME/.local/bin/onlybash\""
	}
	t.Cleanup(func() { installScript = oldInstall })
	f.reg.Version = "0.8.117"
	steps, chk := f.reg.Diagnose(ctx, "gpu")
	if !chk.Usable() {
		t.Fatalf("after install: %+v %+v", chk, steps)
	}
	if b, _ := os.ReadFile(marker); strings.TrimSpace(string(b)) != "v0.8.117" {
		t.Fatalf("installed version %q", b)
	}
	if steps[1].Name != "install" || !steps[1].OK {
		t.Fatalf("steps %+v", steps)
	}
}

func TestSSHTunnelRestartsAfterDrop(t *testing.T) {
	f := newSSHFixture(t)
	ctx := context.Background()
	if !f.reg.Check(ctx, "gpu", true).Usable() {
		t.Fatal("not usable")
	}
	tn := f.reg.tunnel("gpu")
	_ = tn.cmd.Process.Kill()
	<-tn.done
	if !f.reg.Check(ctx, "gpu", true).Usable() {
		t.Fatal("not usable after the tunnel dropped")
	}
	if f.ensures() != 2 || f.reg.tunnel("gpu") == tn {
		t.Fatalf("ensures %d", f.ensures())
	}
	// The remote daemon went away (idle exit) while the tunnel stayed:
	// the handshake fails, and one fresh bootstrap restores it.
	f.key = "rotated-key-after-restart"
	t.Setenv("OB_FAKE_KEY", f.key)
	if chk := f.reg.Check(ctx, "gpu", true); !chk.Usable() {
		t.Fatalf("after the daemon restarted: %+v", chk)
	}
	if f.ensures() != 3 {
		t.Fatalf("ensures %d", f.ensures())
	}
}

// A helper of ssh (ProxyCommand, ProxyJump) keeps ssh's output open after ssh
// has ended. A GitHub Codespace is reached that way: renewing its connection
// waited for the helper for ever, and with it every use of remote hosts.
func TestSSHHelperDoesNotHoldUpTheHost(t *testing.T) {
	f := newSSHFixture(t)
	stub := filepath.Join(t.TempDir(), "ssh")
	// #nosec G306 -- a script to run
	if err := os.WriteFile(stub, []byte(strings.Replace(sshtest.Script, "#!/bin/sh\n", "#!/bin/sh\nsleep 25 &\n", 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	f.reg.now = time.Now
	t.Cleanup(SetSSHCommand(stub))
	h := f.hosts["gpu"]
	tn, err := f.reg.openTunnel(context.Background(), "gpu", h, "127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { tn.close(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(15 * time.Second):
		t.Fatal("ending the tunnel waits for the helper of ssh")
	}
	if out, err := f.reg.run(context.Background(), h, "echo fine"); err != nil || out != "fine\n" {
		t.Fatalf("a command that ended well: %q, %v", out, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := f.reg.run(ctx, h, "sleep 24"); err == nil || time.Since(start) > 15*time.Second {
		t.Fatalf("a command out of time: %v after %s", err, time.Since(start))
	}
}

// Who waits for a host that another call is connecting gives up when its own
// time is over.
func TestSSHWaitForTheHostEnds(t *testing.T) {
	f := newSSHFixture(t)
	f.reg.hostLock("gpu") <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := f.reg.ensureSSH(ctx, "gpu", f.hosts["gpu"], false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	<-f.reg.hostLock("gpu")
}

func TestSSHNeverPassesProxyCommand(t *testing.T) {
	for _, opt := range []string{"ProxyCommand=nc %h %p", "proxycommand nc", "LocalCommand=touch /tmp/x", "PermitLocalCommand=yes", "ControlPath=/tmp/x", "Match exec true"} {
		if err := ValidateSSH("me@gpu", []string{opt}); err == nil {
			t.Errorf("%q accepted", opt)
		}
	}
	for _, target := range []string{"-oProxyCommand=x", "me@gpu;rm", "", "a b"} {
		if err := ValidateSSH(target, nil); err == nil {
			t.Errorf("target %q accepted", target)
		}
	}
	if err := ValidateSSH("me@gpu", []string{"Port=2222", "ProxyJump=bastion", "IdentityFile=~/.ssh/id_gpu"}); err != nil {
		t.Fatal(err)
	}
	f := newSSHFixture(t)
	f.hosts["gpu"] = config.RemoteHost{SSH: "me@gpu", SSHOptions: []string{"ProxyCommand=sh -c 'touch /tmp/pwned'"}}
	chk := f.reg.Check(context.Background(), "gpu", true)
	if chk.Usable() || !strings.Contains(chk.Reason, "may not set ProxyCommand") {
		t.Fatalf("check: %+v", chk)
	}
	if strings.Contains(f.sshLog(), "ProxyCommand") {
		t.Fatal("ProxyCommand reached ssh")
	}
}

func TestSSHUnreachableHost(t *testing.T) {
	f := newSSHFixture(t)
	t.Setenv("OB_STUB_FAIL", "1")
	chk := f.reg.Check(context.Background(), "gpu", true)
	if chk.Status != StatusUnreachable || !strings.Contains(chk.Reason, "ssh me@gpu failed") || !strings.Contains(chk.Reason, "Connection refused") {
		t.Fatalf("check: %+v", chk)
	}
}

func TestSSHTunnelClosesWhenIdle(t *testing.T) {
	f := newSSHFixture(t)
	now := time.Now()
	f.reg.now = func() time.Time { return now }
	if !f.reg.Check(context.Background(), "gpu", true).Usable() {
		t.Fatal("not usable")
	}
	tn := f.reg.tunnel("gpu")
	now = now.Add(20 * time.Minute)
	if closed := f.reg.CloseIdle(15*time.Minute, func(string) bool { return true }); len(closed) != 0 {
		t.Fatal("closed a host with mirrored sessions")
	}
	if closed := f.reg.CloseIdle(15*time.Minute, func(string) bool { return false }); len(closed) != 1 {
		t.Fatalf("closed %v", closed)
	}
	select {
	case <-tn.done:
	case <-time.After(5 * time.Second):
		t.Fatal("tunnel process still running")
	}
	if _, err := os.Stat(tn.sock); !os.IsNotExist(err) {
		t.Fatal("tunnel socket left behind")
	}
	if len(f.reg.Tunnels()) != 0 {
		t.Fatal("tunnel still listed")
	}
	// The shared connection is ended too, and again on Close (a reaped
	// host is still remembered until then).
	if strings.Count(f.sshLog(), "-O exit") != 1 {
		t.Fatalf("ssh -O exit after idle close:\n%s", f.sshLog())
	}
}

// Close ends shared connections even for hosts whose tunnel never came up.
func TestSSHCloseEndsSharedConnections(t *testing.T) {
	f := newSSHFixture(t)
	t.Setenv("OB_FAKE_API", "0") // fails after ssh ran: a master may exist
	_ = f.reg.Check(context.Background(), "gpu", true)
	f.reg.Close()
	if !strings.Contains(f.sshLog(), "-O exit me@gpu") {
		t.Fatalf("no -O exit:\n%s", f.sshLog())
	}
}

// A socket path that is too long for the system gets a short one, private
// to the user and different for each home and host.
func TestTunnelSockLength(t *testing.T) {
	if got := tunnelSock("/home/me/.onlybash/ssh", "gpu"); runtime.GOOS != "windows" && got != "/home/me/.onlybash/ssh/gpu.sock" {
		t.Fatal(got)
	}
	if runtime.GOOS == "windows" {
		t.Skip("no ssh tunnels there")
	}
	long := "/home/" + strings.Repeat("x", 100)
	a, b, c := tunnelSock(long, "gpu"), tunnelSock(long, "cpu"), tunnelSock(long+"y", "gpu")
	if len(a) > 100 || a == b || a == c || a != tunnelSock(long, "gpu") {
		t.Fatal(a, b, c)
	}
	if fi, err := os.Stat(filepath.Dir(a)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatal(fi, err)
	}
	if d := controlDir(long); len(d)+1+40+17 > 100 {
		t.Fatal(d)
	}
}

// Windows' ssh cannot do what an SSH host needs: every use stops before ssh
// is started, with the reason. Runs on every system.
func TestSSHHostRefusedOnWindows(t *testing.T) {
	// Not there: starting it fails with another message.
	t.Cleanup(SetSSHCommand(filepath.Join(t.TempDir(), "no-such-ssh")))
	newReg := func(goos string) (*Registry, string) {
		dir := t.TempDir()
		r := New(func() (map[string]config.RemoteHost, error) {
			return map[string]config.RemoteHost{"gpu": {SSH: "me@gpu"}}, nil
		}, dir)
		r.GOOS = goos
		t.Cleanup(r.Close)
		return r, filepath.Join(dir, "ssh")
	}
	ctx := context.Background()
	r, sshDir := newReg("windows")
	_, diag := r.Diagnose(ctx, "gpu")
	for what, chk := range map[string]Check{"diagnose": diag, "check": r.Check(ctx, "gpu", true)} {
		if chk.Status != StatusMisconfigure || chk.Reason != ErrSSHOnWindows.Error() {
			t.Errorf("%s: %+v", what, chk)
		}
	}
	if _, err := r.Client("gpu"); !errors.Is(err, ErrSSHOnWindows) {
		t.Errorf("client: %v", err)
	}
	if _, err := r.HTTPTransport(context.Background(), "gpu"); !errors.Is(err, ErrSSHOnWindows) {
		t.Errorf("transport: %v", err)
	}
	if _, _, err := r.Usable(ctx, "gpu", true); err == nil || !strings.Contains(err.Error(), "--url") {
		t.Errorf("usable: %v", err)
	}
	if _, err := os.Stat(sshDir); !os.IsNotExist(err) || len(r.ssh.masters) != 0 {
		t.Errorf("ssh was prepared: %v, %d connections", err, len(r.ssh.masters))
	}
	for _, goos := range []string{"linux", "darwin"} {
		r, _ := newReg(goos)
		if chk := r.Check(ctx, "gpu", true); !strings.Contains(chk.Reason, "no-such-ssh") {
			t.Errorf("%s did not start ssh: %+v", goos, chk)
		}
	}
}

// A host that is ready is set up with one command and the tunnel, and its
// requests share connections (card #322).
func TestSSHSavesRoundTrips(t *testing.T) {
	f := newSSHFixture(t)
	ctx := context.Background()
	if chk := f.reg.Check(ctx, "gpu", true); !chk.Usable() {
		t.Fatalf("%+v", chk)
	}
	if n := strings.Count(f.sshLog(), "BatchMode"); n != 2 {
		t.Fatalf("%d ssh commands, want 2:\n%s", n, f.sshLog())
	}
	a, err := f.reg.HTTPTransport(ctx, "gpu")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := f.reg.HTTPTransport(ctx, "gpu"); a != b {
		t.Fatal("each request has a transport, so a connection, of its own")
	}
	// The tunnel is cut and made anew on the same socket: the old transport
	// must not reach the new one.
	_ = f.reg.tunnel("gpu").cmd.Process.Kill()
	<-f.reg.tunnel("gpu").done
	b, err := f.reg.HTTPTransport(ctx, "gpu")
	if err != nil || a == b {
		t.Fatalf("after a cut: %v, old transport: %v", err, a == b)
	}
	req, _ := http.NewRequest("GET", sshBaseURL+"/v1/runtime/info", nil)
	if _, err := a.RoundTrip(req); err == nil {
		t.Fatal("the old transport reaches the new tunnel")
	}
	f.hosts = map[string]config.RemoteHost{}
	f.reg.CloseIdle(time.Hour, func(string) bool { return true })
	if n := f.reg.Tunnels(); len(n) != 0 {
		t.Fatalf("a removed host keeps its tunnel: %v", n)
	}
}

// A step that fails in the one command is named as before.
func TestSSHSetupNamesTheFailedStep(t *testing.T) {
	for step, from := range map[string]string{"daemon": `"daemon ensure") `, "key": `"daemon key") `} {
		f := newSSHFixture(t)
		broken := strings.Replace(fakeOnlybash, from, from+`echo "broken `+step+`" >&2; exit 3; `, 1)
		if err := os.WriteFile(filepath.Join(f.remoteHome, ".local", "bin", "onlybash"), []byte(broken), 0o755); err != nil {
			t.Fatal(err)
		}
		steps, chk := f.reg.Diagnose(context.Background(), "gpu")
		if last := steps[len(steps)-1]; chk.Usable() || last.Name != step || !strings.Contains(last.Detail, "broken "+step) {
			t.Fatalf("%s: %+v %+v", step, steps, chk)
		}
	}
}

// A daemon that has a socket of its own is reached there; one whose sshd does
// not let sockets through, at its port.
func TestSSHForwardsToTheSocket(t *testing.T) {
	for _, open := range []bool{true, false} {
		f := newSSHFixture(t)
		sock := filepath.Join(filepath.Dir(tunnelSock(shortDir(), "x")), fmt.Sprintf("t%d.sock", os.Getpid()))
		_ = os.Remove(sock)
		if open {
			l, err := net.Listen("unix", sock)
			if err != nil {
				t.Fatal(err)
			}
			to, _ := url.Parse(os.Getenv("OB_FAKE_URL"))
			srv := &http.Server{Handler: httputil.NewSingleHostReverseProxy(to), ReadHeaderTimeout: time.Second}
			go func() { _ = srv.Serve(l) }()
			t.Cleanup(func() { _ = srv.Close() })
		}
		t.Setenv("OB_FAKE_SOCKET", sock)
		steps, chk := f.reg.Diagnose(context.Background(), "gpu")
		if !chk.Usable() {
			t.Fatalf("open %v: %+v %+v", open, chk, steps)
		}
		for _, s := range steps {
			if s.Name == "tunnel" && strings.HasSuffix(s.Detail, sock) != open {
				t.Errorf("open %v: %s", open, s.Detail)
			}
		}
	}
}
