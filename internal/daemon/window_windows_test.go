package daemon

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A program that the daemon starts opens no window over the person's others.
func TestNoWindowOpens(t *testing.T) {
	again := func(part string) *exec.Cmd {
		c := exec.Command(os.Args[0], "-test.run=^TestNoWindowOpens$")
		c.Env = append(os.Environ(), "OB_TEST_PART="+part)
		return c
	}
	switch os.Getenv("OB_TEST_PART") {
	case "daemon":
		c := again("command")
		c.Stdout = os.Stdout
		if err := c.Run(); err != nil {
			t.Fatal(err)
		}
		return
	case "command":
		window, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		visible, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible").Call(window)
		said := "HIDDEN"
		if window == 0 {
			said = "NONE"
		} else if visible != 0 {
			said = "VISIBLE"
		}
		_, _ = os.Stdout.WriteString(said + "\n")
		return
	}
	d := again("daemon")
	detach(d)
	out, err := d.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "HIDDEN") && !strings.Contains(string(out), "NONE") {
		t.Errorf("a program of the daemon has a window (%v):\n%s", err, out)
	}
	t.Logf("%s", out)
}
