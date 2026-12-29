//go:build !windows

package tui

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

const canSuspend = true

var errNoShell = errors.New("there is no shell to go back to")

// stopSelf stops the program and those it runs in this terminal, and returns
// when they go on. It is false where the system does not stop them, as nobody
// could continue them: a terminal that has only this program.
func stopSelf() bool {
	goesOn := make(chan os.Signal, 1)
	signal.Notify(goesOn, syscall.SIGCONT)
	defer signal.Stop(goesOn)
	if syscall.Kill(0, syscall.SIGTSTP) != nil {
		return false
	}
	select {
	case <-goesOn:
		return true
	case <-time.After(500 * time.Millisecond):
		return false
	}
}

// afterKill puts the terminal in order when the program was killed and could
// not. The shell waits for a line, and a killed program ends its input
// without one.
const afterKill = `trap '' HUP INT QUIT TERM TSTP TTOU TTIN
read -r line || { stty sane <&3; printf '\033[?1000l\033[?1002l\033[?1003l\033[?1006l\033[?1004l\033[?2004l\033[=0;1u\033[r\033[m\033[?25h\033[?1049l\r\n' >&3; } 2>/dev/null`

// guard is that shell, for as long as the program shows its own screen.
type guard struct {
	line    *os.File
	started chan struct{}
}

func (g *guard) begin(tty *os.File) {
	g.end()
	read, write, err := os.Pipe()
	if err != nil {
		return
	}
	g.line, g.started = write, make(chan struct{})
	go func(started chan struct{}) {
		c := exec.Command("/bin/sh", "-c", afterKill)
		c.Stdin, c.ExtraFiles = read, []*os.File{tty}
		c.Env = []string{"PATH=/usr/bin:/bin"}
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // what ends the program's group does not end it
		err := c.Start()
		_ = read.Close()
		close(started)
		if err == nil {
			_ = c.Wait()
		}
	}(g.started)
}

func (g *guard) end() {
	if g.line == nil {
		return
	}
	<-g.started
	_, _ = g.line.WriteString("done\n")
	_ = g.line.Close()
	g.line = nil
}
