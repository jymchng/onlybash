package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/daemon"
)

func TestDoctorSaysHowTheLastDaemonEnded(t *testing.T) {
	configHome(t)
	gone := exec.Command(os.Args[0], "-test.run=^$")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	m := daemonManager()
	if err := m.WriteLock(daemon.Lock{PID: gone.Process.Pid, Version: "v0.0.1", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run("doctor")
	if !strings.Contains(out, "The last daemon to end unexpectedly: "+time.Now().Format("2006-01-02")) || !strings.Contains(out, m.LogPath()) {
		t.Fatalf("%s", out)
	}
}
