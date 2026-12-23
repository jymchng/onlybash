package daemon

import (
	"os/exec"
	"testing"
	"time"
)

// Card #209: `onlybash update` waited 15 seconds and then said "did not exit"
// when the daemon had been started by a terminal that is still open.
func TestDaemonNobodyWaitedForIsNotAlive(t *testing.T) {
	cmd := exec.Command("sleep", "0.2")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	if !alive(cmd.Process.Pid) {
		t.Fatal("a running process counts as gone")
	}
	for i := 0; alive(cmd.Process.Pid); i++ {
		if i > 100 {
			t.Fatal("a process that ended counts as running")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
