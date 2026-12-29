package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
)

func TestPluginURLAsks(t *testing.T) {
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	w, err := zw.Create("skills/hi/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("Say hi.")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archive.Bytes())
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archive.Bytes()) }))
	defer srv.Close()
	address := srv.URL + "/hello.zip"
	pinned := address + "#sha256=" + hex.EncodeToString(sum[:])

	try := func(store plugins.Store, address, answer string) (dirs int, ok bool, out string) {
		var p *person
		if answer != "" {
			p = personAt(strings.NewReader(answer), "")
		}
		var b bytes.Buffer
		list, ok := addPluginURLs(context.Background(), store, []string{address}, p, &b, &b)
		return len(list), ok, b.String()
	}
	fresh := func() plugins.Store {
		return plugins.Store{Root: filepath.Join(t.TempDir(), "plugins"), Transport: srv.Client().Transport}
	}
	s := fresh()
	if n, ok, out := try(s, address, ""); n != 0 || ok || !strings.Contains(out, "nobody has approved") {
		t.Errorf("without a terminal: %d %v %s", n, ok, out)
	}
	if n, ok, out := try(s, address, "\n"); n != 0 || !ok || !strings.Contains(out, "/hello:hi") {
		t.Errorf("Enter alone: %d %v %s", n, ok, out)
	}
	if n, ok, _ := try(s, address, "y\n"); n != 1 || !ok {
		t.Errorf("yes: %d %v", n, ok)
	}
	if n, ok, out := try(s, address, ""); n != 1 || !ok || out != "" {
		t.Errorf("after the yes: %d %v %s", n, ok, out)
	}
	if n, ok, _ := try(fresh(), pinned, ""); n != 1 || !ok {
		t.Errorf("a digest from outside: %d %v", n, ok)
	}
	t.Setenv(sandbox.InCommand, "1")
	if n, ok, out := try(fresh(), pinned, ""); n != 0 || ok || !strings.Contains(out, "not a command that OnlyBash runs") {
		t.Errorf("a digest from the agent: %d %v %s", n, ok, out)
	}
	t.Setenv(sandbox.InCommand, "") // the daemon knows it all the same
	ask := startedby.Daemon
	defer func() { startedby.Daemon = ask }()
	startedby.Daemon = func() bool { return true }
	for _, typed := range []string{"", "y\n"} {
		if n, ok, out := try(fresh(), pinned, typed); n != 0 || ok || !strings.Contains(out, "not a command that OnlyBash runs") {
			t.Errorf("a digest from the agent without the mark: %d %v %s", n, ok, out)
		}
	}
}
