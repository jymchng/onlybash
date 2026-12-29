package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
)

// kept is what the approvals and settings below the folders hold.
func kept(t *testing.T, dirs ...string) string {
	t.Helper()
	all := ""
	for _, dir := range dirs {
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() && !strings.HasSuffix(p, ".lock") {
				data, _ := os.ReadFile(p)
				all += p + "\n" + string(data) + "\n"
			}
			return nil
		})
	}
	return all
}

// TestAgentCannotApproveForItself: a command that OnlyBash runs changes none
// of the person's answers, on every system. The mark in the environment is
// enough, and so is what the daemon says.
func TestAgentCannotApproveForItself(t *testing.T) {
	dir, status := hooksFolder(t)
	home := config.Home()
	mcpFile := `{"mcpServers":{"db":{"command":"run-db"}}}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(mcpFile), 0o644); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	set := hooks.LoadAll(dir)
	hash := set.Sources[0].ApprovalHash

	hook := func(args []string, in io.Reader, out, errb io.Writer) int { return hooksCommand(args, in, out, errb) }
	server := func(args []string, _ io.Reader, out, errb io.Writer) int { return runMCP(args, out, errb) }
	plugin := func(args []string, in io.Reader, out, errb io.Writer) int {
		c := pluginCLI{wd: dir, in: in, interactive: true, out: out, err: errb}
		return c.run(context.Background(), args)
	}
	t.Setenv(sandbox.InCommand, "1")
	for _, c := range []struct {
		run  func([]string, io.Reader, io.Writer, io.Writer) int
		args string
		says string // what the person is told to run
	}{
		{hook, "approve", "onlybash hooks approve"},
		{hook, "approve --file settings.json --hash " + hash, "onlybash hooks approve --file settings.json\n"},
		{hook, "deny", "onlybash hooks deny"},
		{hook, "revoke --user", "onlybash hooks revoke --user"},
		{server, "approve db", "onlybash mcp approve db"},
		{trustCommand, "", "onlybash trust"},
		{trustCommand, "--hash=sha256:1", "onlybash trust\n"},
		{trustCommand, "--revoke", "onlybash trust --revoke"},
		{plugin, "configure app@team --values-stdin", "onlybash plugin configure app@team\n"},
	} {
		before := kept(t, home, dir)
		var out, errb bytes.Buffer
		code := c.run(strings.Fields(c.args), strings.NewReader("y\ny\n"), &out, &errb)
		if code != exitError || !strings.Contains(errb.String(), "yourself") || !strings.Contains(errb.String(), c.says) || !strings.Contains(errb.String(), wd) {
			t.Errorf("%s: %d\n%s%s", c.args, code, out.String(), errb.String())
		}
		if after := kept(t, home, dir); after != before {
			t.Errorf("%s changed\n%s\nto\n%s", c.args, before, after)
		}
	}
	if status() != hooks.StatusUnapproved {
		t.Fatal(status())
	}
	// Looking, and what only takes away, goes on.
	var out, errb bytes.Buffer
	for _, code := range []int{hook([]string{"list"}, nil, &out, &errb), hook([]string{"help"}, nil, &out, &errb),
		trustCommand([]string{"--help"}, nil, &out, &errb), runMCP([]string{"deny", "db"}, &out, &errb)} {
		if code != exitOK {
			t.Errorf("%d\n%s%s", code, out.String(), errb.String())
		}
	}
	// Without the mark in its environment the daemon still knows it.
	t.Setenv(sandbox.InCommand, "")
	ask := startedby.Daemon
	startedby.Daemon = func() bool { return true }
	before := kept(t, home, dir)
	out.Reset()
	errb.Reset()
	for _, code := range []int{hook([]string{"approve", "--hash", hash}, nil, &out, &errb), server([]string{"approve", "db"}, nil, &out, &errb),
		trustCommand([]string{"--revoke"}, nil, &out, &errb)} {
		if code != exitError {
			t.Errorf("%d\n%s%s", code, out.String(), errb.String())
		}
	}
	if after := kept(t, home, dir); after != before || strings.Count(errb.String(), "onlybash restart") != 3 {
		t.Errorf("changed\n%s\nto\n%s\n%s", before, after, errb.String())
	}
	startedby.Daemon = ask
	// The person's own terminal is not refused.
	if code := hook([]string{"approve", "--hash", hash}, nil, &out, &errb); code != exitOK || status() != hooks.StatusApproved {
		t.Errorf("a person: %d %s\n%s", code, status(), errb.String())
	}
}

// TestAgentCannotTrustByStarting: the question of a start is not one that the
// agent answers on a terminal it made itself, nor is a plugin's.
func TestAgentCannotTrustByStarting(t *testing.T) {
	project := unpacked(t)
	t.Setenv(sandbox.InCommand, "1")
	var w bytes.Buffer
	if ok, _, _ := askToMove(project, strings.NewReader("y\ny\n"), &w); ok {
		t.Errorf("went there:\n%s", w.String())
	}
	if in := personsInput(strings.NewReader("y\n")); in != nil {
		t.Error("a start would ask")
	}
	if _, no := config.UntrustedSettings(project); !no {
		t.Error("trusted")
	}
	t.Setenv(sandbox.InCommand, "")
	ask := startedby.Daemon
	startedby.Daemon = func() bool { return true }
	if ok, _, _ := askToMove(project, strings.NewReader("y\ny\n"), &w); ok {
		t.Errorf("went there without the mark:\n%s", w.String())
	}
	if _, no := config.UntrustedSettings(project); !no {
		t.Error("trusted without the mark")
	}
	startedby.Daemon = ask
	if in := personsInput(strings.NewReader("y\n")); in == nil {
		t.Error("a person is not asked")
	}
}

// TestAgentCannotDeleteOnAnotherHost: the command refuses by itself, before
// any request, so this holds also where the daemon cannot tell who asks.
func TestAgentCannotDeleteOnAnotherHost(t *testing.T) {
	deletes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			deletes++
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv(sandbox.InCommand, "1")
	var out, errb bytes.Buffer
	if code := runRm([]string{"--server", srv.URL, "--on-host", "box:scout"}, &out, &errb); code != exitError || deletes != 0 || !strings.Contains(errb.String(), "onlybash rm --on-host box:scout") {
		t.Errorf("%d, %d requests\n%s", code, deletes, errb.String())
	}
}
