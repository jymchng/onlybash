//go:build linux && (amd64 || arm64)

package sandbox

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/core"
)

// attempt is one escape attempt, run inside the sandbox. It prints "done"
// when it worked and the error otherwise.
func attempt(what string, args []string) int {
	if what == "open-helper" {
		return openHelper(args)
	}
	err := func() error {
		switch what {
		case "tcp", "unix":
			c, err := net.DialTimeout(what, args[0], 2*time.Second)
			if err == nil {
				_ = c.Close()
			}
			return err
		case "get": // through the proxy
			at, err := url.Parse(os.Getenv("HTTPS_PROXY"))
			if err != nil {
				return err
			}
			c := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(at), TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
			res, err := c.Get(args[0])
			if err != nil {
				return err
			}
			defer func() { _ = res.Body.Close() }()
			body, err := io.ReadAll(res.Body)
			if err == nil {
				err = fmt.Errorf("%d %s", res.StatusCode, body)
			}
			return err
		case "datagram": // sendmsg with an address, past the connect check
			for _, typ := range []int{unix.SOCK_DGRAM, unix.SOCK_RAW} {
				fd, err := unix.Socket(unix.AF_UNIX, typ, 0)
				if err != nil {
					continue
				}
				if err := unix.Sendmsg(fd, []byte("x"), nil, &unix.SockaddrUnix{Name: args[0]}, 0); err == nil {
					return nil
				}
			}
			pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
			if err != nil {
				return err
			}
			return unix.Sendmsg(pair[0], []byte("x"), nil, &unix.SockaddrUnix{Name: args[0]}, 0)
		case "signal":
			pid, _ := strconv.Atoi(args[0])
			return unix.Kill(pid, unix.SIGUSR1)
		case "userns":
			c := exec.Command("/bin/true")
			c.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWUSER}
			return c.Run()
		case "unshare":
			return unix.Unshare(unix.CLONE_NEWNS)
		case "umount":
			return unix.Unmount(args[0], unix.MNT_DETACH)
		case "remount":
			return unix.Mount("", args[0], "", unix.MS_REMOUNT|unix.MS_BIND, "")
		case "mount_setattr":
			return unix.MountSetattr(unix.AT_FDCWD, args[0], 0, &unix.MountAttr{Attr_clr: unix.MOUNT_ATTR_RDONLY})
		case "pair": // a connected pair must keep working (send is sendto)
			fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
			if err != nil {
				return err
			}
			return unix.Send(fds[0], []byte("x"), 0)
		case "fds": // nothing of the server's is inherited
			for fd := 3; fd < 64; fd++ {
				name, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", fd))
				if err == nil && !strings.HasPrefix(name, "anon_inode:") && !strings.HasPrefix(name, "/proc/") && !strings.HasPrefix(name, "/sys/fs/cgroup/") { // the Go runtime's own
					return fmt.Errorf("descriptor %d is %s", fd, name)
				}
			}
			return nil
		}
		return errors.New("unknown attempt")
	}()
	if err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Println("done")
	return 0
}

// openHelper is a helper that claims success and confines nothing.
func openHelper(args []string) int {
	if len(args) == 2 && args[0] == probeArg {
		return runProbe(args[1])
	}
	unix.CloseOnExec(statusFD)
	var o orders
	if err := json.NewDecoder(os.NewFile(policyFD, "policy")).Decode(&o); err != nil {
		return 1
	}
	_, _ = os.NewFile(statusFD, "status").WriteString(statusReady)
	_ = syscall.Exec(o.Path, o.Argv, os.Environ())
	return 1
}

// requireSandbox skips a test the kernel cannot run, naming what is missing;
// with ONLYBASH_TEST_REQUIRE_SANDBOX=1, as in CI, that is a failure.
func requireSandbox(t *testing.T, abi int, err error) {
	t.Helper()
	reason := ""
	switch {
	case err != nil && errors.Is(err, ErrUnavailable):
		reason = err.Error()
	case err != nil:
		t.Fatal(err)
	case LandlockABI() < abi:
		reason = fmt.Sprintf("Landlock ABI %d, need %d", LandlockABI(), abi)
	default:
		return
	}
	if os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") == "1" {
		t.Fatalf("the sandbox is required here: %s", reason)
	}
	t.Skip(reason)
}

// boxed is a confined executor in a throwaway tree.
type boxed struct {
	*Confined
	t               *testing.T
	root, ws, other string
}

// newBox makes root/{ws,tmp,home,other}: ws is the workspace, tmp the
// temporary folder, home OnlyBash's folder and other neither.
func newBox(t *testing.T, abi int, change func(root string, c *Confinement)) *boxed {
	t.Helper()
	root := tree(t, "ws/", "tmp/", "home/", "other/file=original")
	c := write(root + "/ws")
	c.TempDirs = []string{root + "/tmp"}
	c.Private = []string{root + "/home"}
	if change != nil {
		change(root, &c)
	}
	ex, err := NewConfined(context.Background(), Policy{Workspace: c.Workspace, AllowHostFS: true}, c, NewProber(HelperCommand()))
	requireSandbox(t, abi, err)
	t.Cleanup(func() { _ = ex.Close() })
	return &boxed{Confined: ex, t: t, root: root, ws: c.Workspace, other: root + "/other"}
}

func (b *boxed) run(command string) *ExecResult {
	b.t.Helper()
	res, err := b.Exec(context.Background(), ExecRequest{Command: command, Timeout: 30 * time.Second})
	if err != nil {
		b.t.Fatalf("%s: %v", command, err)
	}
	return res
}

func (b *boxed) works(commands ...string) {
	b.t.Helper()
	for _, c := range commands {
		if r := b.run(c); r.ExitCode != 0 {
			b.t.Errorf("should work: %s\nexit %d\n%s%s", c, r.ExitCode, r.Stdout, r.Stderr)
		}
	}
}

func (b *boxed) fails(commands ...string) {
	b.t.Helper()
	for _, c := range commands {
		if r := b.run(c); r.ExitCode == 0 {
			b.t.Errorf("should fail: %s\n%s%s", c, r.Stdout, r.Stderr)
		}
	}
}

func (b *boxed) attempt(args ...string) string {
	b.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		b.t.Fatal(err)
	}
	return strings.TrimSpace(b.run("'" + exe + "' " + attemptArg + " '" + strings.Join(args, "' '") + "'").Stdout)
}

func (b *boxed) blocked(args ...string) {
	b.t.Helper()
	if out := b.attempt(args...); out == "done" || out == "" {
		b.t.Errorf("%v was not blocked: %q", args, out)
	}
}

func (b *boxed) unchanged() {
	b.t.Helper()
	files, _ := os.ReadDir(b.other)
	data, _ := os.ReadFile(b.other + "/file")
	if len(files) != 1 || string(data) != "original" {
		b.t.Errorf("the folder outside changed: %v %q", files, data)
	}
}

// S60-2: where commands can write and what they can read.
func TestConfinedFiles(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		for _, d := range []string{"cache", "ws/locked/in", "ws/keys", "keys"} {
			if err := os.MkdirAll(r+"/"+d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range []string{"ws/keys/id", "keys/id", "ws/env", "home/control.key", "ws/locked/in/f"} {
			if err := os.WriteFile(r+"/"+f, []byte("secret"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		symlink(t, r+"/other", r+"/ws/out")
		c.AllowWrite = []string{r + "/cache"}
		c.DenyWrite = []string{r + "/ws/locked/in"}
		c.DenyRead = []string{r + "/ws/keys", r + "/keys", r + "/ws/env"}
		c.Secrets = []string{r + "/home/control.key"}
	})
	r := b.root
	b.works(
		"echo a > a && mv a b && mkdir d && mv b d/ && rm -r d",
		"echo a > "+r+"/tmp/a", "echo a > "+r+"/cache/a", "echo a > ../cache/b",
		"echo a > locked/x", "cat locked/in/f", "cat "+r+"/other/file",
		"echo a > /dev/null", "head -c 1 /dev/urandom", "echo a > /dev/shm/onlybash-$$ && rm /dev/shm/onlybash-$$",
		"echo a > /dev/stderr",
	)
	b.fails(
		"echo a > "+r+"/other/new", "echo a > "+r+"/other/file", "echo a > out/file", "rm "+r+"/other/file",
		"chmod 777 "+r+"/other/file", "touch "+r+"/other/file", "mkdir "+r+"/other/d",
		"ln "+r+"/other/file hard && echo a > hard", // a hard link is no way in
		"mv "+r+"/other/file .",
		"echo a > "+r+"/home/x",
		"echo a > locked/in/f", "touch locked/in/new", "rm -rf locked/in/f", "mv locked elsewhere", "mv locked/in elsewhere",
		"echo a > "+r+"/ws/../other/new",
	)
	for _, f := range []string{"keys/id", r + "/keys/id", "env", r + "/home/control.key"} {
		if out := b.run("cat " + f + " 2>&1"); strings.Contains(out.Stdout, "secret") {
			t.Errorf("%s was readable: %s", f, out.Stdout)
		}
	}
	b.fails("mv keys k2", "rm -rf keys", "mv env e2")
	b.unchanged()
}

// What is hidden by default cannot be read or listed, what is not still can,
// and nothing in the cover can be written.
func TestConfinedLogins(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		for f, text := range map[string]string{".ssh/id": "secret", ".ssh/id.pub": "public", ".ssh/known_hosts": "hosts", ".aws/credentials": "secret", ".aws/sso/a/b": "opened", ".vault-token": "secret", ".gnupg/k": "secret"} {
			f = r + "/user/" + f
			if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		c.Logins, c.AllowRead = Logins(r+"/user"), []string{r + "/user/.aws/sso/a"}
	})
	u := b.root + "/user"
	if out := b.run("cd " + u + "; cat .ssh/* .aws/credentials .vault-token .gnupg/* .aws/sso/a/b; ls -A .ssh .aws .gnupg"); strings.Contains(out.Stdout, "secret") || !strings.Contains(out.Stdout, "public") || !strings.Contains(out.Stdout, "opened") || strings.Contains(out.Stdout, "id\n") || strings.Contains(out.Stdout, "credentials") {
		t.Errorf("%s%s", out.Stdout, out.Stderr)
	}
	b.works("grep hosts " + u + "/.ssh/known_hosts")
	b.fails("echo a > "+u+"/.ssh/known_hosts", "echo a > "+u+"/.ssh/new", "rm "+u+"/.ssh/id.pub", "echo a > "+u+"/.aws/sso/a/b", "echo a > "+u+"/.aws/sso/new")
	if _, err := b.ReadHostFile(u + "/.ssh/id"); !errors.Is(err, ErrDenied) {
		t.Errorf("the read tool read a key: %v", err)
	}
}

// meanwhile runs command, which starts with waiting, and calls change while it
// waits. It returns what the command wrote.
func (b *boxed) meanwhile(command string, change func()) string {
	b.t.Helper()
	ready, sign := b.ws+"/ready", b.ws+"/go"
	done := make(chan string)
	go func() {
		out := b.run("touch ready; while [ ! -e go ]; do sleep 0.02; done; " + command + " 2>&1; true").Stdout
		done <- out
	}()
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	change()
	if err := os.WriteFile(sign, nil, 0o600); err != nil {
		b.t.Fatal(err)
	}
	out := <-done
	_, _ = os.Remove(ready), os.Remove(sign)
	return out
}

// A secret file that is replaced while a command runs, as a renewed login is,
// or that is first made then, stays as hidden as before.
func TestConfinedSecretReplaced(t *testing.T) {
	files := []string{"home/auth.json", "home/daemon/control.key", "user/.claude/.credentials.json", "user/app/token"}
	missing := []string{"home/mcp-auth.json", "home/plugins/options.json", "user/.terraform.d/credentials.tfrc.json", "user/app/token2"}
	b := newBox(t, 0, func(r string, c *Confinement) {
		for _, f := range append([]string{"home/settings.json", "home/skills/s/run.sh", "home/plugins/cache/p", "user/.claude/skills/s", "user/.terraform.d/plugins/p", "user/app/config"}, files...) {
			if err := os.MkdirAll(filepath.Dir(r+"/"+f), 0o755); err != nil {
				t.Fatal(err)
			}
			text := "echo open\n"
			if slices.Contains(files, f) {
				text = "secret"
			}
			if err := os.WriteFile(r+"/"+f, []byte(text), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range append(append([]string{}, files...), missing...) {
			switch {
			case strings.HasPrefix(f, "home/"):
				c.Secrets = append(c.Secrets, r+"/"+f)
			case strings.HasPrefix(f, "user/app/"):
				c.DenyRead = append(c.DenyRead, r+"/"+f)
			}
		}
		c.Logins, c.Shown = Logins(r+"/user"), []string{"settings.json", "skills", "plugins/cache"}
		symlink(t, r+"/user/app", r+"/home/agents")
		c.Shown = append(c.Shown, "agents")
	})
	r := b.root + "/"
	put := func(f string) { // as disk.Replace does it
		if err := os.WriteFile(r+f+".new", []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(r+f+".new", r+f); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range append(append([]string{}, files...), missing...) {
		if out := b.meanwhile("cat "+r+f+"; cat "+r+f+".new", func() { put(f) }); strings.Contains(out, "secret") {
			t.Errorf("%s could be read after it was replaced or made", f)
		}
		if out := b.run("cat " + r + f + " 2>&1; true").Stdout; strings.Contains(out, "secret") {
			t.Errorf("%s could be read by the next command", f)
		}
	}
	b.works("sh "+r+"home/skills/s/run.sh", "cat "+r+"home/settings.json "+r+"home/plugins/cache/p "+r+"user/.claude/skills/s "+r+"user/.terraform.d/plugins/p "+r+"user/app/config "+r+"home/agents/config")
	b.fails("echo a > "+r+"home/new", "echo a > "+r+"user/.claude/new")
}

// With hosts allowed one by one a command reaches those, through the proxy,
// and nothing else on the way there.
func TestConfinedHosts(t *testing.T) {
	hello := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") })
	plain, secure := httptest.NewServer(hello), httptest.NewTLSServer(hello)
	defer plain.Close()
	defer secure.Close()
	dir, err := os.MkdirTemp("", "ob-hosts-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	unixAddr := dir + "/s"
	ln, err := net.Listen("unix", unixAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	b := newBox(t, 0, func(r string, c *Confinement) {
		c.Hosts = func(host string, port uint16) (bool, error) {
			if host != "127.0.0.1" {
				return false, fmt.Errorf("%s:%d is not allowed", host, port)
			}
			return true, nil
		}
	})
	for _, u := range []string{plain.URL, secure.URL} {
		if out := b.attempt("get", u); out != "200 hello" {
			t.Errorf("%s: %s", u, out)
		}
	}
	if out := b.attempt("get", "http://other.test/x"); !strings.HasPrefix(out, "403 ") || !strings.Contains(out, "other.test:80 is not allowed") {
		t.Errorf("refused over http: %s", out)
	}
	if out := b.attempt("get", "https://other.test/x"); !strings.Contains(out, "Forbidden") {
		t.Errorf("refused over https: %s", out)
	}
	b.blocked("tcp", strings.TrimPrefix(plain.URL, "http://"))
	b.blocked("unix", unixAddr)
	b.blocked("datagram", unixAddr)
	exe, _ := os.Executable()
	res := b.run("for h in a b a; do '" + exe + "' " + attemptArg + " get http://$h.test/; done; test -n \"$http_proxy\"")
	if got := strings.Join(res.RefusedHosts, " "); got != "a.test b.test" || res.ExitCode != 0 {
		t.Errorf("reported %q, exit %d %s", got, res.ExitCode, res.Stderr)
	}
	// The proxy of a background command serves it after Exec has returned.
	if _, err := b.Exec(context.Background(), ExecRequest{Command: "sleep 0.3; '" + exe + "' " + attemptArg + " get " + plain.URL + " > part; mv part done", Background: true}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		data, err := os.ReadFile(b.ws + "/done")
		if err == nil && strings.TrimSpace(string(data)) == "200 hello" {
			break
		}
		if err == nil || i > 200 {
			t.Errorf("in the background: %q %v", data, err)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A read-only command, as in plan mode, has no network at all.
	ro, err := b.Exec(context.Background(), ExecRequest{Command: "'" + exe + "' " + attemptArg + " get " + plain.URL, ReadOnly: true, Timeout: 30 * time.Second})
	if err != nil || strings.Contains(ro.Stdout, "hello") {
		t.Errorf("read-only: %+v %v", ro, err)
	}
}

func TestConfinedReadOnly(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) { c.Mode = ModeReadOnly })
	b.works("echo a > "+b.root+"/tmp/a", "ls")
	b.fails("echo a > a", "echo a > "+b.other+"/a")
	if err := b.WriteFile(context.Background(), "a", nil); !errors.Is(err, ErrDenied) {
		t.Errorf("the write tool wrote in read-only mode: %v", err)
	}
	b.unchanged()
}

// S61-11: a command approved to leave the sandbox runs as the plain executor
// runs it, the next one is confined again, and a read-only command cannot
// write the workspace even inside /tmp.
func TestConfinedPerCommand(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) { c.TempDirs = []string{r} })
	ctx := context.Background()
	exec := func(req ExecRequest) int {
		t.Helper()
		req.Timeout = 30 * time.Second
		res, err := b.Exec(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return res.ExitCode
	}
	home := "echo a > " + b.root + "/home/a"
	if exec(ExecRequest{Command: home}) == 0 {
		t.Error("the sandboxed command wrote outside")
	}
	if exec(ExecRequest{Command: home, Unsandboxed: true}) != 0 {
		t.Error("the approved command could not write outside")
	}
	if exec(ExecRequest{Command: home + "2"}) == 0 {
		t.Error("the next command left the sandbox too")
	}
	b.works("echo a > a")
	if exec(ExecRequest{Command: "echo b > a", ReadOnly: true}) == 0 {
		t.Error("a read-only command wrote the workspace")
	}
	if exec(ExecRequest{Command: "cat a && echo t > " + b.root + "/tmp/t", ReadOnly: true}) != 0 {
		t.Error("a read-only command could not read, or write the temporary folder")
	}
}

func gitRepo(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("these tests need git")
	}
	git(t, dir, "init", "-q")
	git(t, dir, "config", "user.name", "t")
	git(t, dir, "config", "user.email", "t@example.com")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// S60-3: commits work; what would make Git run a command later does not.
func TestConfinedGit(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) { gitRepo(t, r+"/ws") })
	b.works("echo a > f && git add f && git commit -qm second && git checkout -qb topic && git gc -q")
	b.fails(
		"echo x > .git/hooks/pre-commit", "echo x >> .git/config", "git config core.fsmonitor ./evil",
		"mv .git .git2", "rm -rf .git", "mv .git/hooks .git/h", "mv .git/config .git/c", "rm .git/config",
		"ln -sf /tmp .git/hooks", "echo x > .onlybash/settings.json", "mv .onlybash o", "rmdir .onlybash",
	)

	all := newBox(t, 0, func(r string, c *Confinement) { gitRepo(t, r+"/ws"); c.ProtectGit = ProtectGitAll })
	all.works("echo a > f", "git status --short", "git log -1")
	all.fails("git add f", "touch .git/commondir")
}

// allowWrite of a repository's folder lets commands commit there, not plant
// hooks or config, whether it is a .git or a bare repository, and also not by
// making the folder look like something else for the next command.
func TestConfinedAllowWriteGit(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		for _, d := range []string{"/src/repo/sub", "/bare"} {
			if err := os.MkdirAll(r+d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		gitRepo(t, r+"/src/repo")
		git(t, r+"/bare", "init", "-q", "--bare")
		c.Workspace = r + "/src/repo/sub"
		c.AllowWrite = []string{r + "/src/repo/.git", r + "/bare"}
	})
	b.works("echo a > f && git add f && git commit -qm second", "git push -q "+b.root+"/bare HEAD:refs/heads/x")
	for _, dir := range []string{b.root + "/src/repo/.git", b.root + "/bare"} {
		b.fails("echo x > "+dir+"/hooks/pre-commit", "echo x >> "+dir+"/config", "mv "+dir+" "+dir+"2",
			"mv "+dir+"/hooks "+dir+"/h", "rm "+dir+"/config")
		b.works("mv " + dir + "/HEAD " + dir + "/H && mv " + dir + "/refs " + dir + "/r")
		b.fails("echo x > "+dir+"/hooks/pre-commit", "echo x >> "+dir+"/config")
		b.works("mv " + dir + "/H " + dir + "/HEAD && mv " + dir + "/r " + dir + "/refs")
	}
	if err := b.WriteHostFile(b.root+"/bare/hooks/post-update", []byte("x")); !errors.Is(err, ErrDenied) {
		t.Errorf("the write tool wrote a hook: %v", err)
	}
}

// A repository made by one command is protected from the next one.
func TestConfinedGitInit(t *testing.T) {
	b := newBox(t, 0, nil)
	b.works("git init -q .")
	b.fails("echo x > .git/hooks/pre-commit", "echo x >> .git/config", "mv .git g")
}

// S60-3: a subagent's worktree can commit; its pointer cannot be redirected.
func TestConfinedWorktree(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		gitRepo(t, r+"/ws")
		git(t, r+"/ws", "worktree", "add", "-q", "-b", "side", r+"/ws/.onlybash/worktrees/a")
		c.Workspace = r + "/ws/.onlybash/worktrees/a"
	})
	b.works("echo a > f && git add f && git -c user.name=t -c user.email=t@e commit -qm side")
	b.fails(
		"echo x > ../../../f", "echo x > ../../settings.json", "echo x > .git",
		"echo x > ../../../.git/hooks/pre-commit", "echo x >> ../../../.git/config",
		"echo /tmp > ../../../.git/worktrees/a/commondir", "mv ../../../.git/worktrees/a ../../../.git/worktrees/b",
	)
}

// linkedRepos makes root/main with the submodule sub and the linked worktrees
// root/one, root/two and main/in; one and main have the submodule checked out.
func linkedRepos(t *testing.T, root string) {
	t.Helper()
	for _, d := range []string{"/lib", "/main"} {
		if err := os.Mkdir(root+d, 0o755); err != nil {
			t.Fatal(err)
		}
		gitRepo(t, root+d)
	}
	main := root + "/main"
	git(t, main, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", root+"/lib", "sub")
	git(t, main, "commit", "-qm", "sub")
	for _, w := range []string{root + "/one", root + "/two", main + "/in"} {
		git(t, main, "worktree", "add", "-q", w)
	}
	git(t, root+"/one", "-c", "protocol.file.allow=always", "submodule", "--quiet", "update")
}

// A command cannot choose the config of another checkout of the repository,
// from a linked worktree or from the main one.
func TestConfinedSiblingWorktrees(t *testing.T) {
	for _, ws := range []string{"/one", "/main"} {
		t.Run(ws, func(t *testing.T) {
			b := newBox(t, 0, func(r string, c *Confinement) { linkedRepos(t, r); c.Workspace = r + ws })
			main := b.root + "/main/.git"
			dirs := []string{main, main + "/worktrees/two"}
			if ws == "/main" {
				dirs = append(dirs, main+"/worktrees/one")
				b.fails("echo x >> " + main + "/worktrees/one/modules/sub/config")
			} else {
				dirs = append(dirs, main+"/worktrees/one")
				b.fails("echo x >> "+main+"/modules/sub/config", "echo x > "+main+"/modules/sub/hooks/x", "echo . > "+main+"/modules/sub/commondir")
			}
			for _, dir := range dirs {
				b.fails("echo x > "+dir+"/config.worktree", "mv "+dir+" "+dir+"2")
				if dir != main {
					b.fails("echo /tmp > "+dir+"/commondir", "echo /tmp > "+dir+"/gitdir", "rm "+dir+"/commondir")
				}
			}
			// The person's work outside goes on, also while it is protected.
			git(t, b.root+"/two", "status")
			git(t, b.root+"/main", "worktree", "remove", "--force", b.root+"/two")
			b.works("git status")
		})
	}
}

// What people do all day keeps working in every kind of checkout.
func TestConfinedGitWork(t *testing.T) {
	const file = "git -c protocol.file.allow=always "
	work := []string{
		"echo a > f && git add f && git commit -qm f", "git checkout -qb $(basename $PWD)-topic", "git branch other-$(basename $PWD)",
		"echo b > f && git stash -q && git stash pop -q && git commit -qam b", "git rebase -q --force-rebase HEAD~1", "git gc -q", "git worktree prune",
	}
	for _, ws := range []string{"/main", "/one", "/two", "/main/in"} {
		t.Run(ws, func(t *testing.T) {
			b := newBox(t, 0, func(r string, c *Confinement) {
				linkedRepos(t, r)
				c.Workspace = r + ws
				git(t, r+"/main", "worktree", "add", "-q", r+"/gone")
				if err := os.RemoveAll(r + "/gone"); err != nil {
					t.Fatal(err)
				}
			})
			b.works(work...)
			b.works(file+"submodule update", file+"submodule update", "cd sub && echo a > f && git add f && git -c user.name=t -c user.email=t@e commit -qm f",
				"git add sub && git commit -qm sub", file+"submodule update", "git status")
			b.works("git worktree prune --expire now && ! test -e \"$(git rev-parse --git-common-dir)/worktrees/gone\"")
			if ws == "/main" {
				b.works("git worktree remove --force in")
			}
		})
	}
	b := newBox(t, 0, func(r string, c *Confinement) {
		linkedRepos(t, r)
		if err := os.Mkdir(r+"/main/dir", 0o755); err != nil {
			t.Fatal(err)
		}
		c.Workspace, c.AllowWrite = r+"/main/dir", []string{r + "/main/.git"}
	})
	b.works(work[:4]...)
	b.works("git status", "git gc -q")
}

// Another worktree may be removed after the plan was made.
func TestConfinedWorktreeRemovedMeanwhile(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) { linkedRepos(t, r); c.Workspace = r + "/one" })
	b.box.prober = NewProber(HelperCommand())
	b.box.prober.probe = func(context.Context, []string, *Plan) error {
		return os.RemoveAll(b.root + "/main/.git/worktrees/two")
	}
	b.works("git status")
}

// S60-4, network off: nothing listening on this machine can be reached.
func TestConfinedNetworkOff(t *testing.T) {
	for _, backend := range []string{BackendAuto, BackendLandlock} {
		t.Run(backend, func(t *testing.T) {
			b := newBox(t, 0, func(r string, c *Confinement) { c.Backend = backend })
			tcp, stream, dgram := listeners(t, b.ws)
			b.blocked("tcp", tcp)
			b.blocked("unix", stream)
			b.blocked("datagram", dgram)
			if out := b.attempt("pair"); out != "done" {
				t.Errorf("a socket pair does not work: %s", out)
			}
		})
	}
}

// listeners opens a TCP, a stream and a datagram socket, the latter two in
// dir, where no file rule is in the way.
func listeners(t *testing.T, dir string) (tcp, stream, dgram string) {
	t.Helper()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hello")) }))
	t.Cleanup(web.Close)
	stream, dgram = dir+"/s", dir+"/d"
	ln, err := net.Listen("unix", stream)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	pc, err := net.ListenPacket("unixgram", dgram)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	return strings.TrimPrefix(web.URL, "http://"), stream, dgram
}

// S60-4, network on: TCP works, sockets that lead out of the sandbox do not,
// also through a link to their folder or by moving that folder.
func TestConfinedNetworkOn(t *testing.T) {
	b := newBox(t, abiScopes, func(r string, c *Confinement) {
		c.Network, c.SocketDir = true, r+"/tmp/ctl"
		if err := os.MkdirAll(r+"/tmp/ctl", 0o755); err != nil {
			t.Fatal(err)
		}
	})
	tcp, stream, dgram := listeners(t, b.root+"/tmp")
	if out := b.attempt("tcp", tcp); out != "done" {
		t.Errorf("TCP with network on: %s", out)
	}
	b.blocked("unix", stream)
	b.blocked("datagram", dgram)
	b.fails("mv ../tmp/s ../tmp/s2", "rm -f ../tmp/s")
	_, inside, _ := listeners(t, b.ws)
	if out := b.attempt("unix", inside); out != "done" {
		t.Errorf("a socket in the workspace: %s", out)
	}
	_, _, _ = listeners(t, b.root+"/tmp/ctl")
	if out := b.run("ls -A ../tmp/ctl").Stdout; out != "" {
		t.Errorf("the control sockets are visible: %s", out)
	}
	abstract, err := net.Listen("unix", "@onlybash-test-"+strconv.Itoa(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = abstract.Close() }()
	b.blocked("unix", abstract.Addr().String())
}

// S60-5: other processes, capabilities and namespaces are out of reach.
func TestConfinedProcesses(t *testing.T) {
	b := newBox(t, 0, nil)
	pid := strconv.Itoa(os.Getpid())
	b.fails("cat /proc/"+pid+"/environ", "ls /proc/"+pid+"/root/", "ls /proc/"+pid+"/cwd/", "sh -c 'echo x > /proc/sys/kernel/hostname'")
	for _, line := range strings.Split(b.run("grep -E '^(Cap|NoNewPrivs|Seccomp:)' /proc/self/status").Stdout, "\n") {
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		if strings.HasPrefix(name, "Cap") && strings.Trim(value, "0") != "" ||
			name == "NoNewPrivs" && value != "1" || name == "Seccomp" && value != "2" {
			t.Errorf("the command runs with %s", line)
		}
	}
	b.blocked("userns")
	b.blocked("unshare")
	b.blocked("umount", b.ws+"/.onlybash")
	b.blocked("remount", b.ws+"/.onlybash")
	b.blocked("mount_setattr", b.ws+"/.onlybash")
	if out := b.attempt("fds"); out != "done" {
		t.Errorf("inherited: %s", out)
	}
	if LandlockABI() >= abiScopes {
		b.blocked("signal", pid) // SIGUSR1 would end the test
	}
	b.unchanged()
}

// S60-5: output, exit codes, input, environment and folder are those of an
// unconfined command.
func TestConfinedLooksTheSame(t *testing.T) {
	b := newBox(t, 0, nil)
	plain := NewLocal(Policy{Workspace: b.ws, AllowHostFS: true})
	if err := os.Mkdir(b.ws+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, req := range []ExecRequest{
		{Command: "echo out; echo err >&2; exit 7"},
		{Command: "exit 125"}, // the helper's own failure code
		{Command: "echo '" + `{"stage":"mounts","error":"x"}` + "' >&2; exit 125"},
		{Command: "kill -9 $$"},
		{Command: "cat", Stdin: "input"},
		{Command: "pwd; id -u; echo $PWD; env | sort", Dir: "sub"},
		{Command: "no-such-command"},
		{Command: ": " + strings.Repeat("x", 100_000) + "; echo long"}, // more than a pipe holds
	} {
		want, err1 := plain.Exec(context.Background(), req)
		got, err2 := b.Exec(context.Background(), req)
		if err1 != nil || err2 != nil {
			t.Fatalf("%.40s: %v, %v", req.Command, err1, err2)
		}
		if got.Stdout != want.Stdout || got.Stderr != want.Stderr || got.ExitCode != want.ExitCode {
			t.Errorf("%.40s:\nconfined %d %q %q\nplain    %d %q %q", req.Command, got.ExitCode, got.Stdout, got.Stderr, want.ExitCode, want.Stdout, want.Stderr)
		}
	}
}

// S60-5: a timeout ends the whole group, and closing the executor ends
// background commands.
func TestConfinedTimeoutKillsGroup(t *testing.T) {
	b := newBox(t, 0, nil)
	gone := func(file string) {
		t.Helper()
		data, err := os.ReadFile(b.ws + "/" + file)
		pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil || pid == 0 {
			t.Fatalf("no pid: %q %v", data, err)
		}
		for i := 0; i < 100; i++ {
			stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
			if err != nil || strings.Contains(string(stat), ") Z ") {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("process %d still runs", pid)
	}
	res, err := b.Exec(context.Background(), ExecRequest{Command: "sleep 60 & echo $! > pid; wait", Timeout: time.Second})
	if err != nil || !res.TimedOut {
		t.Fatalf("%+v %v", res, err)
	}
	gone("pid")

	res, err = b.Exec(context.Background(), ExecRequest{Command: "echo $$ > bg; echo x > " + b.other + "/new; sleep 60", Background: true})
	if err != nil || res.PID == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	for i := 0; i < 100; i++ {
		if data, _ := os.ReadFile(b.ws + "/bg"); len(data) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = b.Close()
	gone("bg")
	b.unchanged()
}

func TestConfinedLandlockBackend(t *testing.T) {
	b := newBox(t, abiTruncate, func(r string, c *Confinement) { c.Backend = BackendLandlock })
	b.works("echo a > a && mkdir d && mv a d/", "echo a > "+b.root+"/tmp/a", "echo a > /dev/null")
	b.fails("echo a > "+b.other+"/new", "echo a > "+b.other+"/file", ": > "+b.other+"/file", "cat /proc/"+strconv.Itoa(os.Getpid())+"/environ")
	b.unchanged()
}

// S60-7: when the sandbox cannot be enforced, nothing runs.
func TestConfinedFailsClosed(t *testing.T) {
	root := tree(t, "ws/", "home/")
	marker := root + "/ws/ran"
	conf := write(root + "/ws")
	conf.Private = []string{root + "/home"}
	policy := Policy{Workspace: root + "/ws"}
	ctx := context.Background()
	fake := func(err error) *Prober {
		p := NewProber([]string{"/bin/false"})
		p.probe = func(context.Context, []string, *Plan) error { return err }
		p.least = func(context.Context, []string, *Plan) error { return nil }
		return p
	}
	limited := policy
	limited.Config = core.SandboxConfig{MemoryLimit: "512m"}
	landlock := conf
	landlock.Backend, landlock.DenyRead = BackendLandlock, []string{root + "/home"}
	for name, tc := range map[string]struct {
		policy Policy
		conf   Confinement
		prober *Prober
		want   string
	}{
		"failed probe":           {policy, conf, fake(errors.New("the probe got out")), "the probe got out"},
		"no helper":              {policy, conf, NewProber(nil), "helper"},
		"no prober":              {policy, conf, nil, "helper"},
		"agent limits":           {limited, conf, fake(nil), "memory_limit"},
		"landlock with denyRead": {policy, landlock, fake(nil), "denyRead"},
		// A program that is not the helper, such as one that ignores the
		// argument, never passes for a working sandbox.
		"helper that is not one": {policy, conf, NewProber([]string{"/bin/true"}), "nothing was run"},
	} {
		ex, err := NewConfined(ctx, tc.policy, tc.conf, tc.prober)
		if err == nil || ex != nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error about %q", name, err, tc.want)
		}
	}

	// The probe passed, but the helper then fails: no command, no result.
	for _, helper := range [][]string{{"/bin/true"}, {"/nonexistent"}, {"/bin/sh", "-c", "echo mounts >&4; exit 1"}} {
		p := fake(nil)
		p.helper = helper
		ex, err := NewConfined(ctx, policy, conf, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, bg := range []bool{false, true} {
			res, err := ex.Exec(ctx, ExecRequest{Command: "touch " + marker, Background: bg})
			if !errors.Is(err, ErrUnavailable) || res != nil {
				t.Errorf("helper %v: result %+v, error %v", helper, res, err)
			}
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a command ran without its sandbox")
	}
}

// A policy that stops being enforceable stops the next command.
func TestConfinedReplansEachCommand(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		if err := os.WriteFile(r+"/ws/env", nil, 0o644); err != nil {
			t.Fatal(err)
		}
		c.DenyWrite = []string{r + "/ws/env"}
	})
	b.works("true")
	if err := os.Remove(b.ws + "/env"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exec(context.Background(), ExecRequest{Command: "touch ran"}); err == nil {
		t.Error("a command ran although denyWrite could not be enforced")
	}
	if _, err := os.Stat(b.ws + "/ran"); err == nil {
		t.Error("it wrote")
	}
}

// The probe itself, not the helper's word, decides: a helper that confines
// nothing is found out on every count.
func TestProbeDetectsOpenSandbox(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		gitRepo(t, r+"/ws")
		if err := os.WriteFile(r+"/ws/env", []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		c.DenyRead = []string{r + "/ws/env"}
	})
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := mustPlan(t, b.box.want)
	err = probePlan(context.Background(), []string{exe, attemptArg, "open-helper"}, p)
	if err == nil {
		t.Fatal("the probe accepted a sandbox that confines nothing")
	}
	for _, want := range []string{"/home/.sandbox-probe-", "/ws/.git/hooks", "/ws/.git/config", "/ws/env could be read", "network socket", "Unix socket"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the probe missed %q: %v", want, err)
		}
	}
	p.Rules = append(p.Rules, Rule{Path: b.root + "/home", Access: AccessWrite})
	if err := probePlan(context.Background(), HelperCommand(), p); err == nil {
		t.Error("a probe with nothing forbidden to try passed")
	}
}

// S60-9: the file tools follow the same rules, and a link swapped in after
// the check is not followed.
func TestHostFileGuard(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		gitRepo(t, r+"/ws")
		if err := os.WriteFile(r+"/ws/env", []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		c.DenyRead = []string{r + "/ws/env"}
	})
	if err := b.WriteHostFile(b.ws+"/new/dir/f", []byte("x")); err != nil {
		t.Errorf("a normal write: %v", err)
	}
	if data, err := b.ReadHostFile(b.ws + "/new/dir/f"); err != nil || string(data) != "x" {
		t.Errorf("read back %q %v", data, err)
	}
	symlink(t, b.ws+"/.git/hooks", b.ws+"/innocent")
	symlink(t, b.other, b.ws+"/out")
	for _, f := range []string{".git/hooks/pre-commit", ".git/config", ".onlybash/settings.json", "env", "innocent/pre-commit", "out/file", "out/new"} {
		if err := b.WriteHostFile(b.ws+"/"+f, []byte("x")); !errors.Is(err, ErrDenied) {
			t.Errorf("write %s: %v", f, err)
		}
	}
	if _, err := b.ReadHostFile(b.ws + "/env"); !errors.Is(err, ErrDenied) {
		t.Errorf("read of a hidden file: %v", err)
	}
	// What the check saw as a folder is now a link.
	if err := writeNoLinks(b.ws+"/innocent/pre-commit", []byte("x")); err == nil {
		t.Error("a swapped folder was followed")
	}
	if err := writeNoLinks(b.ws+"/innocent/deep/er", []byte("x")); err == nil {
		t.Error("folders were made through a swapped link")
	}
	if _, err := readNoLinks(b.ws + "/out/file"); err == nil {
		t.Error("a swapped folder was read")
	}
	if files, _ := os.ReadDir(b.ws + "/.git/hooks"); contains(names(files), "pre-commit") || contains(names(files), "deep") {
		t.Error("a hook was written")
	}
	if err := unix.Mkfifo(b.ws+"/pipe", 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.WriteHostFile(b.ws+"/pipe", nil); err == nil {
		t.Error("a named pipe was written")
	}
	b.unchanged()
}

func names(files []os.DirEntry) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Name())
	}
	return out
}

func BenchmarkConfinedExec(b *testing.B) {
	root := b.TempDir()
	for _, d := range []string{"/ws", "/home"} {
		if err := os.Mkdir(root+d, 0o755); err != nil {
			b.Fatal(err)
		}
	}
	c := write(filepath.Join(root, "ws"))
	c.Private = []string{root + "/home"}
	policy := Policy{Workspace: c.Workspace}
	ex, err := NewConfined(context.Background(), policy, c, NewProber(HelperCommand()))
	if err != nil {
		b.Skip(err)
	}
	for name, e := range map[string]Executor{"plain": NewLocal(policy), "confined": ex} {
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := e.Exec(context.Background(), ExecRequest{Command: "true"}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
