package server

import (
	"context"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/ownshell"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/remote/sshtest"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/steadytest"
	"github.com/jymchng/onlybash/internal/workflow/script"
	"github.com/jymchng/onlybash/internal/workflow/script/engine"
)

func TestMain(m *testing.M) {
	sshtest.MaybeServe() // the ssh stub's -L helper (PRD-013 tests)
	// Only the sandbox helper may be started from this binary otherwise; a
	// copy started for any other reason must not run the tests again.
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		if os.Args[1] == sandbox.HelperArg {
			os.Exit(sandbox.RunHelper(os.Args[2:]))
		}
		if os.Args[1] == ownshell.Arg {
			os.Exit(ownshell.Main(os.Args[2:]))
		}
		if os.Args[1] == script.EngineArg {
			os.Exit(engine.Main(os.Stdin, os.Stdout))
		}
		os.Exit(1)
	}
	steadytest.SeparateConnections()
	os.Exit(m.Run())
}

// 016 S11: a host reached over SSH. The first use bootstraps it (binary,
// daemon ensure, key over the channel, Unix-socket tunnel); a session
// spawned there completes and notifies; with no mirror left the tunnel
// closes after the idle period.
func TestSSHHostSpawnNotifyAndIdleClose(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("Windows' ssh has no Unix-socket tunnels or shared connections")
	}
	// Before the servers start: cleanups run last-in first-out, so the
	// stub stays in place until both servers have closed.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	stub, err := sshtest.Write(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remote.SetSSHCommand(stub))
	oldReap := tunnelReapInterval
	tunnelReapInterval = 50 * time.Millisecond
	t.Cleanup(func() { tunnelReapInterval = oldReap })
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "ran on the ssh host"}})
	remoteHome := filepath.Join(dir, "remote")
	if err := os.MkdirAll(filepath.Join(remoteHome, ".local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The "remote" onlybash: its daemon is server B.
	fake := "#!/bin/sh\ncase \"$1 $2\" in\n" +
		"\"version --json\") echo '{\"version\":\"v9\",\"api_version\":1}' ;;\n" +
		"\"daemon ensure\") echo '{\"url\":\"" + p.hosts["box"].URL + "\",\"version\":\"v9\",\"pid\":1}' ;;\n" +
		"\"daemon key\") echo '" + tokenB + "' ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(remoteHome, ".local", "bin", "onlybash"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OB_STUB_EXE", exe)
	t.Setenv("OB_STUB_LOG", filepath.Join(dir, "ssh.log"))
	t.Setenv("OB_STUB_REMOTE_HOME", remoteHome)
	t.Setenv("ONLYBASH_REMOTE_IDLE_MS", "200")
	p.setHost("lab", config.RemoteHost{SSH: "me@lab", AllowSpawn: true, Description: "ssh-only lab box"})

	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "viassh", Host: "lab", Notify: true,
		Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.SessionID, "lab:ses_") {
		t.Fatalf("result: %+v", res)
	}
	notes := p.notices(t, 1)
	if !strings.Contains(notes[0], "ran on the ssh host") {
		t.Fatalf("notice: %v", notes)
	}
	if tunnels := p.a.remote.reg.Tunnels(); len(tunnels) != 1 || tunnels[0] != "lab" {
		t.Fatalf("tunnels %v", tunnels)
	}
	// B saw the control key read over SSH, never A's own token.
	for _, r := range p.front.requests() {
		if strings.Contains(r, secretTokenA) {
			t.Fatalf("A's token reached B:\n%s", r)
		}
	}
	log, _ := os.ReadFile(filepath.Join(dir, "ssh.log"))
	if strings.Contains(string(log), tokenB) || !strings.Contains(string(log), "BatchMode=yes") {
		t.Fatalf("ssh log:\n%s", log)
	}
	// While the mirror exists the tunnel stays, idle or not.
	time.Sleep(500 * time.Millisecond)
	if len(p.a.remote.reg.Tunnels()) != 1 {
		t.Fatal("tunnel closed while a mirrored session exists")
	}
	if _, err := p.a.Store.PurgeSession(ctx, res.SessionID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle tunnel closed", func() bool { return len(p.a.remote.reg.Tunnels()) == 0 })
}
