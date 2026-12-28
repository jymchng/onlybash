package main

import (
	"bytes"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/web"
)

// What may not run refuses with a sentence, and starts no daemon.
func TestWebRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	managed := filepath.Join(t.TempDir(), "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	try := func(want string, args ...string) {
		t.Helper()
		var out, errb bytes.Buffer
		if code := runCLI(append([]string{"web"}, args...), &out, &errb); code == exitOK || !strings.Contains(errb.String(), want) || out.Len() > 0 {
			t.Errorf("%v: exit %d, %q, %q", args, code, out.String(), errb.String())
		}
		if files, _ := os.ReadDir(home); len(files) > 0 {
			t.Fatalf("%v left something: %v", args, files)
		}
	}
	try("--cert", "--addr", "0.0.0.0:0")
	try("--cert", "--addr", ":0")
	try("go together", "--addr", "0.0.0.0:0", "--cert", "x.pem")
	try("https://", "--addr", "0.0.0.0:0", "--behind-proxy", "http://box.example")
	try("not running", "link")
	try("unexpected", "--addr", "127.0.0.1:0", "more")

	t.Setenv(sandbox.InCommand, "1")
	try("only you can do this", "--addr", "127.0.0.1:0")
	try("only you can do this", "link")
	try("only you can do this", "devices", "revoke", "all")
	t.Setenv(sandbox.InCommand, "")

	if err := os.WriteFile(managed, []byte(`{"disableWebUI":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	try("disableWebUI", "--addr", "127.0.0.1:0")
}

func TestWebDevices(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	run := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := runCLI(append([]string{"web"}, args...), &out, &errb)
		return code, out.String() + errb.String()
	}
	if code, out := run("devices"); code != exitOK || !strings.Contains(out, "No browser") {
		t.Errorf("%d %q", code, out)
	}
	if err := web.OpenDevices(config.Home()).Serving("http://127.0.0.1:8081"); err != nil {
		t.Fatal(err)
	}
	if code, out := run("link"); code != exitOK || !strings.Contains(out, "http://127.0.0.1:8081/#code=") {
		t.Errorf("%d %q", code, out)
	}
	if code, out := run("devices", "revoke", "nobody"); code == exitOK || !strings.Contains(out, "nobody") {
		t.Errorf("%d %q", code, out)
	}
	if code, out := run("devices", "revoke", "all"); code != exitOK || !strings.Contains(out, "Signed out: 0") {
		t.Errorf("%d %q", code, out)
	}
}

func TestWebAddress(t *testing.T) {
	named := &x509.Certificate{DNSNames: []string{"box.example"}}
	numbered := &x509.Certificate{IPAddresses: []net.IP{net.IPv4(10, 0, 0, 5)}}
	for want, r := range map[string]web.Reach{
		"http://127.0.0.1:8081":    {Addr: "127.0.0.1:8081"},
		"https://box.example:8443": {Addr: "0.0.0.0:8443", Cert: named},
		"https://10.0.0.5:8443":    {Addr: "0.0.0.0:8443", Cert: numbered},
		"https://ui.example":       {Addr: "0.0.0.0:80", Proxy: "ui.example"},
	} {
		if got := webAddress(&r); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}
