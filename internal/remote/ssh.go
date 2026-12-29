package remote

// Hosts reached over SSH (PRD-013). `remoteHosts.gpu = {"ssh": "me@gpu"}`
// is enough: on first use OnlyBash runs the system ssh binary (so the
// person's ~/.ssh/config, agent, jump hosts and known-hosts policy apply),
// checks that a compatible onlybash is installed there (installing it only
// when the host allows it), starts or finds the person's daemon on that
// machine, reads its control key over the SSH channel (kept in memory,
// never written here), and forwards the daemon's loopback port to a Unix
// socket under ~/.onlybash/ssh. Clients of the host then speak HTTP over
// that socket. Nothing listens on the remote machine but its loopback.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// Overridable by tests.
var (
	// installScript is the remote command that installs onlybash at
	// version (a tag, vX.Y.Z); the installer verifies checksums.txt.
	installScript = func(version string) string {
		return "curl -fsSL https://onlybash.uvwx.ai/install.sh | ONLYBASH_VERSION=" + shQuote(version) + " sh"
	}
	// tunnelWait bounds how long a new tunnel may take to come up. On a line
	// with 2 s of delay the handshake of ssh alone takes 20 to 30 s.
	tunnelWait = 60 * time.Second
)

// sshBin is the ssh client binary; tests swap it (SetSSHCommand) while
// background goroutines may run it, so it is read atomically.
var sshBin atomic.Pointer[string]

func init() {
	ssh := "ssh"
	sshBin.Store(&ssh)
}

func sshCommand() string { return *sshBin.Load() }

// sshBaseURL is the base URL of a host reached over its tunnel; the Unix
// socket transport ignores the host part.
const sshBaseURL = "http://onlybash-ssh"

// Step is one stage of an SSH host's bootstrap, for `onlybash remote test`.
type Step struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// refusedSSHOptions may not appear in sshOptions: they run commands on
// this machine or replace the options OnlyBash depends on.
var refusedSSHOptions = map[string]bool{
	"proxycommand": true, "localcommand": true, "permitlocalcommand": true,
	"knownhostscommand": true, "remotecommand": true, "match": true, "include": true,
	"controlmaster": true, "controlpath": true, "controlpersist": true, "batchmode": true,
	"localforward": true, "remoteforward": true, "dynamicforward": true,
	"streamlocalbindunlink": true, "exitonforwardfailure": true,
}

// ValidateSSH checks an SSH host's target and extra options.
func ValidateSSH(target string, options []string) error {
	if target == "" || strings.HasPrefix(target, "-") || strings.ContainsAny(target, " \t\n'\"`$;|&<>") {
		return errs.Errorf("ssh target %q: use user@host or a Host from ~/.ssh/config", target)
	}
	for _, o := range options {
		key := o
		if i := strings.IndexAny(o, "= \t"); i >= 0 {
			key = o[:i]
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" || strings.ContainsAny(o, "\n\r") {
			return errs.Errorf("sshOptions entry %q is not Key=Value", o)
		}
		if refusedSSHOptions[key] {
			return errs.Errorf("sshOptions may not set %s", o[:len(key)])
		}
	}
	return nil
}

// ErrSSHOnWindows says why SSH hosts do not work from Windows, and what does.
var ErrSSHOnWindows = errors.New("hosts reached over ssh do not work from Windows: its ssh cannot share a connection (ControlMaster), " +
	"which OnlyBash needs; use a host with a url instead: onlybash remote add <name> --url https://…")

// SSHSupported is nil when SSH hosts work from goos.
func SSHSupported(goos string) error {
	if goos == "windows" {
		return ErrSSHOnWindows
	}
	return nil
}

// sshTunnel is one host's forwarded API.
type sshTunnel struct {
	cfg     config.RemoteHost
	cmd     *exec.Cmd
	done    chan struct{}
	sock    string
	tr      *hostTransport // over sock, for all requests
	key     string         // the remote daemon's control key: memory only
	version string
	url     string
	lastUse time.Time
}

func (t *sshTunnel) alive() bool {
	select {
	case <-t.done:
		return false
	default:
		return true
	}
}

// sshState is the registry's SSH side.
type sshState struct {
	mu      sync.Mutex
	tunnels map[string]*sshTunnel
	hostMu  map[string]chan struct{} // a host's lock: full while held
	// masters is every host whose shared connection (ControlMaster) this
	// registry may have started, so Close ends them all.
	masters map[string]config.RemoteHost
	// life ends, by end, with Close: the connections being made (connectSSH).
	life       context.Context
	end        context.CancelFunc
	connecting sync.WaitGroup
}

func (r *Registry) hostLock(name string) chan struct{} {
	r.ssh.mu.Lock()
	defer r.ssh.mu.Unlock()
	if r.ssh.hostMu == nil {
		r.ssh.hostMu = map[string]chan struct{}{}
	}
	m := r.ssh.hostMu[name]
	if m == nil {
		m = make(chan struct{}, 1)
		r.ssh.hostMu[name] = m
	}
	return m
}

func (r *Registry) tunnel(name string) *sshTunnel {
	r.ssh.mu.Lock()
	defer r.ssh.mu.Unlock()
	return r.ssh.tunnels[name]
}

// sshDir holds ControlMaster sockets and tunnel sockets (0700).
func (r *Registry) sshDir() (string, error) {
	dir := filepath.Join(r.authDir, "ssh")
	if r.authDir == "" {
		dir = filepath.Join(os.TempDir(), fmt.Sprintf("onlybash-ssh-%d", os.Getuid()))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// controlDir is where ControlMaster sockets go: dir, unless that makes the
// socket path too long for ssh (%C is 40 characters, and ssh adds a
// 17-character suffix while it binds; Unix socket paths stop at ~104).
func controlDir(dir string) string {
	if len(dir)+1+40+17 <= 100 {
		return dir
	}
	if short := shortDir(); short != "" {
		return short
	}
	return dir
}

// shortDir is a private folder with a short path, or "". macOS's own
// temporary folder is too long for a socket, so it is not used there.
func shortDir() string {
	tmp := os.TempDir()
	if len(tmp) > 20 && runtime.GOOS != "windows" {
		tmp = "/tmp"
	}
	short := filepath.Join(tmp, fmt.Sprintf("ob-ssh-%d", os.Getuid()))
	_ = os.Mkdir(short, 0o700)
	// Chmod fails on a folder of another user.
	if fi, err := os.Lstat(short); err != nil || !fi.IsDir() || os.Chmod(short, 0o700) != nil {
		return ""
	}
	return short
}

// tunnelSock is the socket of a host's tunnel: <dir>/<name>.sock, unless
// that is too long for a socket.
func tunnelSock(dir, name string) string {
	sock := filepath.Join(dir, name+".sock")
	if len(sock) <= 100 {
		return sock
	}
	if short := shortDir(); short != "" {
		sum := sha256.Sum256([]byte(sock)) // other homes have hosts of this name too
		return filepath.Join(short, hex.EncodeToString(sum[:12])+".sock")
	}
	return sock
}

// sshArgs is the options every bootstrap command uses: never prompt, and
// share one connection (ControlMaster) between them.
func (r *Registry) sshArgs(h config.RemoteHost) ([]string, error) {
	if err := ValidateSSH(h.SSH, h.SSHOptions); err != nil {
		return nil, err
	}
	dir, err := r.sshDir()
	if err != nil {
		return nil, err
	}
	args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=15",
		"-o", "ControlMaster=auto", "-o", "ControlPersist=10m", "-o", "ControlPath=" + filepath.Join(controlDir(dir), "%C")}
	for _, o := range h.SSHOptions {
		args = append(args, "-o", o)
	}
	return args, nil
}

// remoteError is a failed remote command.
type remoteError struct {
	exit   int
	stderr string
	err    error
}

func (e *remoteError) Error() string {
	msg := strings.TrimSpace(e.stderr)
	if msg == "" && e.err != nil {
		msg = e.err.Error()
	}
	return msg
}

// sshFailed: ssh itself failed (exit 255), not the remote command.
func (e *remoteError) sshFailed() bool { return e.exit == 255 }

// run runs script on the host with sh, and returns its stdout.
func (r *Registry) run(ctx context.Context, h config.RemoteHost, script string) (string, error) {
	args, err := r.sshArgs(h)
	if err != nil {
		return "", err
	}
	r.ssh.mu.Lock()
	if r.ssh.masters == nil {
		r.ssh.masters = map[string]config.RemoteHost{}
	}
	r.ssh.masters[h.SSH+"\x00"+strings.Join(h.SSHOptions, "\x00")] = h
	r.ssh.mu.Unlock()
	args = append(args, h.SSH, "sh -c "+shQuote(script))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, sshCommand(), args...)
	stdout, stderr := capped{most: maxSSHAnswer, over: cancel}, capped{most: maxSSHSaid}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Stdin = nil
	cmd.Cancel = func() error { return endSSH(cmd.Process) }
	cmd.WaitDelay = sshEndWait
	// ErrWaitDelay: the command ended well, a helper of ssh still has its output.
	err = cmd.Run()
	if stdout.cut {
		return "", errs.Errorf("%s sent more than %d KB where a short answer was expected; it was not read further. Does its shell write something at login?", h.SSH, maxSSHAnswer>>10)
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		exit := -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exit = ee.ExitCode()
		}
		return stdout.String(), &remoteError{exit: exit, stderr: capText(sshSays(stderr.String(), h.SSH), 600), err: err}
	}
	return stdout.String(), nil
}

// binScript finds onlybash on the host: settings binary, PATH, then
// ~/.local/bin (where the installer puts it; not on PATH for
// non-interactive shells).
func binScript(h config.RemoteHost) string {
	bin := `""`
	switch {
	case strings.HasPrefix(h.Binary, "~/"):
		bin = `"$HOME"/` + shQuote(h.Binary[2:])
	case h.Binary != "":
		bin = shQuote(h.Binary)
	}
	return `B=` + bin + `; if [ -z "$B" ]; then B=$(command -v onlybash 2>/dev/null) || B=""; ` +
		`if [ -z "$B" ] && [ -x "$HOME/.local/bin/onlybash" ]; then B="$HOME/.local/bin/onlybash"; fi; fi; ` +
		`if [ -z "$B" ]; then echo "onlybash is not installed" >&2; exit 127; fi; `
}

// sectionMark parts the answers of setupScript.
const sectionMark = "--onlybash--"

// setupScript asks for all a host that is ready has to say in one command:
// its version, then the daemon's address and its control key. It stops after
// the version unless that speaks this api, and where a step fails: then the
// steps are taken one by one, which gives the error.
func setupScript(h config.RemoteHost) string {
	var fits []string
	for v := MinAPIVersion; v <= MaxAPIVersion; v++ {
		fits = append(fits, fmt.Sprintf(`*'"api_version": %d'[!0-9]*|*'"api_version":%d'[!0-9]*`, v, v))
	}
	return binScript(h) + `V=$("$B" version --json) || exit $?; printf '%s\n' "$V"; case "$V" in ` + strings.Join(fits, "|") + `) ;; *) exit 0 ;; esac; ` +
		`echo ` + sectionMark + `; "$B" daemon ensure --json 2>/dev/null || exit 0; echo ` + sectionMark + `; "$B" daemon key 2>/dev/null; exit 0`
}

type remoteVersion struct {
	Version    string `json:"version"`
	APIVersion int    `json:"api_version"`
}

type ensured struct {
	URL     string `json:"url"`
	Version string `json:"version"`
	PID     int    `json:"pid"`
	Socket  string `json:"socket"` // "" from an older version
}

// bootstrap connects a host: binary, daemon, key, tunnel. It returns the
// steps it took; the tunnel is nil when a step failed.
func (r *Registry) bootstrap(ctx context.Context, name string, h config.RemoteHost) (*sshTunnel, []Step, error) {
	var steps []Step
	fail := func(step, detail string) (*sshTunnel, []Step, error) {
		steps = append(steps, Step{Name: step, Detail: detail})
		return nil, steps, errs.Errorf("%s: %s", step, detail)
	}
	var ready []string // the daemon's answer and its key, when asked at once
	version := func() (remoteVersion, error) {
		out, err := r.run(ctx, h, setupScript(h))
		parts := strings.Split(out, sectionMark+"\n")
		out, ready = parts[0], parts[1:]
		var v remoteVersion
		if err != nil {
			return v, err
		}
		if jerr := json.Unmarshal([]byte(strings.TrimSpace(out)), &v); jerr != nil {
			return remoteVersion{}, nil // an onlybash too old for --json
		}
		return v, nil
	}
	v, err := version()
	var re *remoteError
	if errors.As(err, &re) && re.sshFailed() {
		return fail("ssh", fmt.Sprintf("ssh %s failed: %s", h.SSH, re.Error()))
	}
	if err != nil && !(errors.As(err, &re) && re.exit == 127) {
		return fail("ssh", err.Error())
	}
	steps = append(steps, Step{Name: "ssh", OK: true, Detail: h.SSH})
	installCmd := "curl -fsSL https://onlybash.uvwx.ai/install.sh | sh"
	if err != nil || v.APIVersion < MinAPIVersion {
		what := "onlybash is not installed there"
		if err == nil {
			what = fmt.Sprintf("onlybash %s there is too old (api_version %d)", v.Version, v.APIVersion)
			if v.Version == "" {
				what = "onlybash there is too old (it has no `version --json`)"
			}
		}
		if !h.Install {
			return fail("onlybash", fmt.Sprintf("%s: run `%s` on %s, or set remoteHosts.%s.install to true", what, installCmd, h.SSH, name))
		}
		tag := r.Version
		if tag == "" || tag == "dev" || strings.Contains(tag, "dev") {
			return fail("onlybash", what+"; this is a development build, so there is no release to pin: install onlybash there yourself")
		}
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		if _, ierr := r.run(ctx, h, installScript(tag)); ierr != nil {
			return fail("install", fmt.Sprintf("installing onlybash %s failed: %v", tag, ierr))
		}
		steps = append(steps, Step{Name: "install", OK: true, Detail: "onlybash " + tag})
		if v, err = version(); err != nil || v.APIVersion < MinAPIVersion {
			return fail("onlybash", "onlybash still missing or too old after installing")
		}
	}
	if v.APIVersion > MaxAPIVersion {
		return fail("onlybash", fmt.Sprintf("onlybash %s there speaks api_version %d; this OnlyBash speaks %d", v.Version, v.APIVersion, MaxAPIVersion))
	}
	steps = append(steps, Step{Name: "onlybash", OK: true, Detail: fmt.Sprintf("%s (api %d)", v.Version, v.APIVersion)})

	var out string
	if len(ready) == 2 {
		out = ready[0]
	} else if out, err = r.run(ctx, h, binScript(h)+`exec "$B" daemon ensure --json`); err != nil {
		return fail("daemon", fmt.Sprintf("onlybash daemon ensure failed: %v", err))
	}
	var en ensured
	if jerr := json.Unmarshal([]byte(strings.TrimSpace(out)), &en); jerr != nil || en.URL == "" {
		return fail("daemon", fmt.Sprintf("unexpected answer from onlybash daemon ensure: %q", capText(out, 200)))
	}
	u, err := url.Parse(en.URL)
	if err != nil || u.Port() == "" || !isLoopback(u.Hostname()) {
		return fail("daemon", fmt.Sprintf("the daemon there listens on %q, not a loopback port", en.URL))
	}
	steps = append(steps, Step{Name: "daemon", OK: true, Detail: fmt.Sprintf("%s (pid %d, %s)", en.URL, en.PID, en.Version)})

	key := ""
	if len(ready) == 2 {
		key = strings.TrimSpace(ready[1])
	}
	if key == "" {
		key, err = r.run(ctx, h, binScript(h)+`exec "$B" daemon key`)
		key = strings.TrimSpace(key)
	}
	if err != nil || key == "" {
		detail := "no key"
		if err != nil {
			detail = err.Error()
		}
		return fail("key", "reading the daemon's control key failed: "+detail)
	}
	steps = append(steps, Step{Name: "key", OK: true, Detail: "read over ssh, kept in memory"})

	to := "127.0.0.1:" + u.Port()
	var t *sshTunnel
	if path.IsAbs(en.Socket) && !strings.ContainsAny(en.Socket, ":%\\ ") {
		// The daemon knows who connects there: at its port, sshd cannot be
		// told from a program that hides.
		if t, err = r.openTunnel(ctx, name, h, en.Socket); err == nil && !t.answers(ctx) {
			t.close() // sshd may forbid sockets (AllowStreamLocalForwarding)
			t = nil
		} else if err == nil {
			to = en.Socket
		}
	}
	if t == nil {
		if t, err = r.openTunnel(ctx, name, h, to); err != nil {
			return fail("tunnel", err.Error())
		}
	}
	t.key, t.version, t.url = key, en.Version, en.URL
	steps = append(steps, Step{Name: "tunnel", OK: true, Detail: t.sock + " → " + to})
	return t, steps, nil
}

// answers reports whether something at the other end speaks HTTP.
func (t *sshTunnel) answers(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sshBaseURL+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := t.tr.RoundTrip(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return true
}

// openTunnel forwards to, a port or a socket on the host, to a Unix socket here. It
// uses its own connection (not the ControlMaster), so ending the process
// ends the forward.
func (r *Registry) openTunnel(ctx context.Context, name string, h config.RemoteHost, to string) (*sshTunnel, error) {
	dir, err := r.sshDir()
	if err != nil {
		return nil, err
	}
	sock := tunnelSock(dir, name)
	_ = os.Remove(sock)
	args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "ExitOnForwardFailure=yes", "-o", "StreamLocalBindUnlink=yes",
		"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3"}
	for _, o := range h.SSHOptions {
		args = append(args, "-o", o)
	}
	args = append(args, "-N", "-L", sock+":"+to, h.SSH)
	cmd := exec.Command(sshCommand(), args...)
	stderr := capped{most: maxSSHSaid}
	cmd.Stderr = &stderr
	cmd.WaitDelay = sshEndWait
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	t := &sshTunnel{cfg: h, cmd: cmd, done: make(chan struct{}), sock: sock, tr: newHostTransport(client.UnixTransport(sock)), lastUse: r.now()}
	go func() {
		_ = cmd.Wait()
		close(t.done)
	}()
	deadline := time.Now().Add(tunnelWait)
	for {
		if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
			_ = c.Close()
			_ = os.Chmod(sock, 0o600)
			return t, nil
		}
		select {
		case <-t.done:
			return nil, errs.Errorf("ssh -L exited: %s", capText(sshSays(stderr.String(), h.SSH), 600))
		case <-ctx.Done():
			t.close()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.close()
			return nil, errs.Errorf("the tunnel did not come up within %s; the connection is too slow, or something in between holds it. %s", tunnelWait, capText(sshSays(stderr.String(), h.SSH), 600))
		}
	}
}

// sshEndWait is how long an ssh that was asked to end may take, and how long
// its output is waited for once it has ended. A helper of ssh (ProxyCommand,
// ProxyJump) holds that output too and can outlive it: without a limit, the
// wait for a killed ssh never ended, with the host's lock held.
const sshEndWait = 2 * time.Second

// endSSH asks ssh to end. Killed, it would leave its helper running.
func endSSH(p *os.Process) error {
	if p.Signal(syscall.SIGTERM) == nil {
		return nil
	}
	return p.Kill()
}

func (t *sshTunnel) close() {
	if t == nil {
		return
	}
	t.tr.retire()
	if t.cmd.Process != nil && t.alive() {
		_ = endSSH(t.cmd.Process)
		select {
		case <-t.done:
		case <-time.After(sshEndWait):
			_ = t.cmd.Process.Kill()
			<-t.done // at most sshEndWait more: cmd.WaitDelay
		}
	}
	_ = os.Remove(t.sock)
}

// ensureSSH returns a host's live tunnel, bootstrapping it when there is
// none, it died, the host's settings changed, or force is set.
func (r *Registry) ensureSSH(ctx context.Context, name string, h config.RemoteHost, force bool) (*sshTunnel, []Step, error) {
	if err := SSHSupported(r.GOOS); err != nil {
		return nil, nil, err
	}
	l := r.hostLock(name)
	select {
	case l <- struct{}{}:
		defer func() { <-l }()
	case <-ctx.Done(): // another call is still connecting it
		return nil, nil, ctx.Err()
	}
	if t := r.tunnel(name); t != nil {
		if !force && t.alive() && sameHost(t.cfg, h) {
			r.touch(t)
			return t, nil, nil
		}
		r.dropTunnel(name, t)
	}
	t, steps, err := r.bootstrap(ctx, name, h)
	if err != nil {
		return nil, steps, err
	}
	r.ssh.mu.Lock()
	if r.ssh.tunnels == nil {
		r.ssh.tunnels = map[string]*sshTunnel{}
	}
	r.ssh.tunnels[name] = t
	r.ssh.mu.Unlock()
	r.mu.Lock()
	r.dropClient(name)
	r.mu.Unlock()
	return t, steps, nil
}

func (r *Registry) dropTunnel(name string, t *sshTunnel) {
	r.ssh.mu.Lock()
	if r.ssh.tunnels[name] == t {
		delete(r.ssh.tunnels, name)
	}
	r.ssh.mu.Unlock()
	t.close()
	r.mu.Lock()
	r.dropClient(name)
	r.mu.Unlock()
}

func (r *Registry) touch(t *sshTunnel) {
	r.ssh.mu.Lock()
	t.lastUse = r.now()
	r.ssh.mu.Unlock()
}

func sameHost(a, b config.RemoteHost) bool {
	if a.SSH != b.SSH || a.Binary != b.Binary || len(a.SSHOptions) != len(b.SSHOptions) {
		return false
	}
	for i := range a.SSHOptions {
		if a.SSHOptions[i] != b.SSHOptions[i] {
			return false
		}
	}
	return true
}

// sshClient is the API client over a host's tunnel.
func (r *Registry) sshClient(ctx context.Context, name string, h config.RemoteHost) (*client.Client, error) {
	t, err := r.connectSSH(ctx, name, h)
	if err != nil {
		return nil, errs.Errorf("host %q: %w", name, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cc, ok := r.clients[name]; ok && cc.tok == t.key {
		return cc.c, nil
	}
	c := client.New(sshBaseURL, client.WithToken(t.key), client.WithHTTPClient(&http.Client{Transport: t.tr, Timeout: requestTimeout}), client.WithAnswerLimit(client.FollowedHost))
	r.dropClient(name)
	r.clients[name] = cachedClient{cfg: h, tok: t.key, c: c}
	return c, nil
}

// sshHandshake is the handshake of an SSH host: through the tunnel, and
// after one fresh bootstrap when the tunnel or the daemon behind it is
// gone (the remote daemon may have exited when idle).
func (r *Registry) sshHandshake(ctx context.Context, name string, h config.RemoteHost) Check {
	out := Check{At: r.now()}
	for attempt := 0; attempt < 2; attempt++ {
		t, _, err := r.ensureSSH(ctx, name, h, attempt > 0)
		if err != nil {
			out.Status, out.Reason = sshStatus(err), err.Error()
			return out
		}
		c := client.New(sshBaseURL, client.WithToken(t.key), client.WithHTTPClient(&http.Client{Transport: t.tr, Timeout: 10 * time.Second}), client.WithAnswerLimit(client.FollowedHost))
		hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		info, err := c.RuntimeInfo(hctx)
		cancel()
		if err != nil {
			out.Status, out.Reason = classify(err)
			continue
		}
		return r.judge(out, info)
	}
	return out
}

func sshStatus(err error) string {
	msg := err.Error()
	switch {
	case strings.HasPrefix(msg, "ssh:"), strings.HasPrefix(msg, "tunnel:"):
		return StatusUnreachable
	case strings.HasPrefix(msg, "onlybash:") && strings.Contains(msg, "speaks api_version"):
		return StatusIncompatible
	}
	return StatusMisconfigure
}

// Diagnose bootstraps an SSH host afresh and handshakes through the
// tunnel, returning every step (`onlybash remote test`).
func (r *Registry) Diagnose(ctx context.Context, name string) ([]Step, Check) {
	h, ok := r.Config(name)
	if !ok || h.SSH == "" || h.URL != "" {
		return nil, r.Check(ctx, name, true)
	}
	_, steps, err := r.ensureSSH(ctx, name, h, true)
	if err != nil {
		return steps, Check{At: r.now(), Status: sshStatus(err), Reason: err.Error()}
	}
	chk := r.Check(ctx, name, true)
	steps = append(steps, Step{Name: "handshake", OK: chk.Usable(), Detail: firstNonEmpty(chk.Reason, chk.Status+" · "+chk.MachineID)})
	return steps, chk
}

// IdleAfter is how long an SSH tunnel with no mirrored session stays open
// unused (ONLYBASH_REMOTE_IDLE_MS, default 15 minutes).
func IdleAfter() time.Duration {
	if d, ok := envvar.Millis("ONLYBASH_REMOTE_IDLE_MS"); ok && d > 0 {
		return d
	}
	return 15 * time.Minute
}

// CloseIdle closes the tunnels of hosts that keep does not hold on to and
// that have not been used for idle. It returns the hosts closed.
func (r *Registry) CloseIdle(idle time.Duration, keep func(host string) bool) []string {
	r.retireChanged()
	r.ssh.mu.Lock()
	var stale []string
	for name, t := range r.ssh.tunnels {
		if !t.alive() || (r.now().Sub(t.lastUse) >= idle && (keep == nil || !keep(name))) {
			stale = append(stale, name)
		}
	}
	r.ssh.mu.Unlock()
	for _, name := range stale {
		if t := r.tunnel(name); t != nil {
			r.dropTunnel(name, t)
			r.exitMaster(t.cfg)
		}
	}
	return stale
}

// exitMaster ends a host's shared SSH connection, if one is open.
func (r *Registry) exitMaster(h config.RemoteHost) {
	args, err := r.sshArgs(h)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, sshCommand(), append(args, "-O", "exit", h.SSH)...).Run()
	r.ssh.mu.Lock()
	delete(r.ssh.masters, h.SSH+"\x00"+strings.Join(h.SSHOptions, "\x00"))
	r.ssh.mu.Unlock()
}

// Tunnels is the hosts with a tunnel open.
func (r *Registry) Tunnels() []string {
	r.ssh.mu.Lock()
	defer r.ssh.mu.Unlock()
	var out []string
	for name, t := range r.ssh.tunnels {
		if t.alive() {
			out = append(out, name)
		}
	}
	return out
}

// Close ends every tunnel and shared SSH connection.
func (r *Registry) Close() {
	r.endConnecting()
	r.ssh.mu.Lock()
	tunnels := r.ssh.tunnels
	r.ssh.tunnels = nil
	masters := r.ssh.masters
	r.ssh.masters = nil
	r.ssh.mu.Unlock()
	for name, t := range tunnels {
		t.close()
		r.mu.Lock()
		r.dropClient(name)
		r.mu.Unlock()
	}
	r.mu.Lock()
	for name := range r.clients {
		r.dropClient(name)
	}
	r.mu.Unlock()
	for _, h := range masters {
		r.exitMaster(h)
	}
}

// sshTransport is the proxy transport of an SSH host.
func (r *Registry) sshTransport(ctx context.Context, name string, h config.RemoteHost) (http.RoundTripper, error) {
	t, err := r.connectSSH(ctx, name, h)
	if err != nil {
		return nil, err
	}
	return t.tr, nil
}

//go:noinline
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func capText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// SetSSHCommand replaces the ssh binary, for tests (internal/remote/sshtest);
// the returned func restores it.
func SetSSHCommand(path string) (restore func()) {
	old := sshBin.Load()
	sshBin.Store(&path)
	return func() { sshBin.Store(old) }
}
