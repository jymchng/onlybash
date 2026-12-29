//go:build !linux || !(amd64 || arm64)

package sandbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/jymchng/onlybash/internal/errs"
)

const supported = false

// guard follows one confined command's start.
type guard struct {
	plan  *Plan
	proxy *proxy
}

func attach(*exec.Cmd, []string, *Plan, Hosts) (*guard, error) { return nil, errUnsupported() }
func (*guard) started() error                                  { return errUnsupported() }
func (*guard) startFailed(err error) error                     { return err }
func (*guard) close()                                          {}

func probePlan(context.Context, []string, *Plan) error { return errUnsupported() }
func tryLeast(context.Context, []string, *Plan) error  { return errUnsupported() }
func readNoLinks(string) ([]byte, error)               { return nil, errUnsupported() }
func writeNoLinks(string, []byte) error                { return errUnsupported() }

func errUnsupported() error { return errs.Errorf("sandbox: not supported here: %w", ErrUnavailable) }

// LandlockABI is the kernel's Landlock version, 0 without it.
func LandlockABI() int { return 0 }

// RunHelper is the sandbox helper's main function.
func RunHelper([]string) int {
	fmt.Fprintln(os.Stderr, errUnsupported())
	return 1
}
