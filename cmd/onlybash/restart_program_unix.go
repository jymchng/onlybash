//go:build unix

package main

import (
	"os"
	"syscall"
)

// becomeProgram runs path in the place of this program. It returns only when
// that failed.
func becomeProgram(path string, args []string) (int, error) {
	return 0, syscall.Exec(path, append([]string{os.Args[0]}, args...), os.Environ())
}
