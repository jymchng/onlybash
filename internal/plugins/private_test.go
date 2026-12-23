package plugins

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// bareRepo is a bare copy of the sample plugin at <root>/team/fmt.git.
func bareRepo(t *testing.T) (root string) {
	t.Helper()
	src := repo(t, sample)
	root = t.TempDir()
	gitIn(t, root, "clone", "-q", "--bare", src, filepath.Join(root, "team", "fmt.git"))
	return root
}

func gitHome(t *testing.T, config string) {
	t.Helper()
	home := t.TempDir()
	// The empty helper drops the system's: macOS's keychain would ask.
	write(t, home, map[string]string{".gitconfig": "[credential]\n helper =\n" + config})
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
}

// A private repository over https: git's own credential helper signs in, and
// without one the install fails at once, with no prompt and no secret shown.
func TestPrivateHTTPSRepository(t *testing.T) {
	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend")
	if runtime.GOOS == "windows" {
		backend += ".exe"
	}
	if _, err := os.Stat(backend); err != nil {
		t.Skip("git-http-backend is not installed")
	}
	h := &cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + bareRepo(t), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=safe.directory", "GIT_CONFIG_VALUE_0=*"}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me" || p != "s3cret-token" {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)
	url := srv.URL + "/team/fmt.git"
	tls := ""
	if runtime.GOOS == "windows" {
		tls = "[http]\n sslBackend = openssl\n" // the default there reads the system's certificates only
	}

	gitHome(t, tls)
	s := newStore(t)
	if _, err := s.Prepare(context.Background(), url, ""); err == nil {
		t.Fatal("installed without signing in")
	}

	gitHome(t, tls+"[credential]\n helper = \"!f() { echo username=me; echo password=s3cret-token; }; f\"\n")
	g := install(t, s, url)
	if _, err := loaded(t, s, g.ID); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" { // there git's own configuration decides
		_ = os.Unsetenv("GIT_SSL_CAINFO") // t.Setenv above restores it
		if _, err := newStore(t).Prepare(context.Background(), url, ""); err == nil || !strings.Contains(err.Error(), "NODE_EXTRA_CA_CERTS") {
			t.Errorf("an unknown authority: %v", err)
		}
		t.Setenv("NODE_EXTRA_CA_CERTS", ca)
		install(t, newStore(t), url)
	}
	_ = filepath.WalkDir(s.Root, func(p string, d os.DirEntry, _ error) error {
		if d != nil && d.Type().IsRegular() {
			if data, _ := os.ReadFile(p); strings.Contains(string(data), "s3cret-token") {
				t.Errorf("the password is in %s", p)
			}
		}
		return nil
	})
}

// A private repository over ssh, through the person's own ssh command, which
// may never ask for anything.
func TestPrivateSSHRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	root, dir := bareRepo(t), t.TempDir()
	log := filepath.Join(dir, "log")
	write(t, dir, map[string]string{"ssh.sh": "#!/bin/sh\necho \"$*\" >> '" + log + "'\nfor last; do :; done\ncd '" + root + "' && exec sh -c \"$last\"\n"})
	gitHome(t, "")
	t.Setenv("GIT_SSH_COMMAND", filepath.Join(dir, "ssh.sh")+" -i key")
	for _, url := range []string{"git@host.example:team/fmt.git", "ssh://git@host.example" + root + "/team/fmt.git"} {
		s := newStore(t)
		g := install(t, s, url)
		if _, err := loaded(t, s, g.ID); err != nil {
			t.Fatalf("%s: %v", url, err)
		}
	}
	data, _ := os.ReadFile(log)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if !strings.HasPrefix(line, "-i key ") || !strings.Contains(line, "BatchMode=yes") {
			t.Errorf("ssh called with %q", line)
		}
	}
}
