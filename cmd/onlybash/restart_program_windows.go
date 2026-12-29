package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// becomeProgram runs path with this program's console and waits for it, since
// Windows cannot put one program in the place of another.
func becomeProgram(path string, args []string) (int, error) {
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	signal.Ignore(os.Interrupt) // it is the other one's
	err := cmd.Wait()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, nil
}
