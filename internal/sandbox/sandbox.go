// Package sandbox provides execution isolation for agent commands. The model
// may run arbitrary commands; infrastructure decides where the blast radius
// ends.
package sandbox

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// ErrDenied is returned when a command violates the sandbox policy.
var ErrDenied = errors.New("command denied by sandbox policy")

// ErrUnavailable means the executor could not run the command at all (for
// the docker backend: the daemon is unreachable), as opposed to the command
// running and failing.
var ErrUnavailable = errors.New("executor unavailable")

// ErrMissing is the ErrUnavailable of a computer that has no sandbox: the
// system does not allow or know what it is made of. A sandbox that worked
// before, or whose test went wrong in any other way, is not missing.
var ErrMissing = errs.Errorf("no sandbox on this computer (%w)", ErrUnavailable)

// ExecRequest describes one command to execute.
type ExecRequest struct {
	Command    string // shell command line (passed to /bin/sh -c)
	Shell      string // the shell that reads Command; "" for shell.Path
	Prelude    string // shell code that goes before Command, shown nowhere
	Dir        string // working directory inside the workspace
	Env        map[string]string
	Stdin      string
	Timeout    time.Duration // 0 means executor default
	MaxOutput  int64         // bytes; 0 means executor default
	Background bool          // detach and return immediately with a pid
	// Output, when set, also receives stdout and stderr as they are written
	// (a background shell's live log). The result still carries both.
	Output io.Writer
	// Unsandboxed runs the command as the plain local executor does. Only
	// for a command a person approved to leave the sandbox (PRD-061).
	Unsandboxed bool
	// ReadOnly confines the command to a read-only sandbox without network,
	// whatever the executor's own mode. Without a sandbox it is an error.
	ReadOnly bool
	// Path are folders for the end of the PATH. Local only.
	Path []string
	// Bound ends the command with this process too, also when that is killed.
	// It takes no Stdin and needs a POSIX shell. Local only.
	Bound bool
	// NotAfterUs ends the command when this process is killed, as Bound does.
	// What the command leaves behind at its own end goes on. It has no effect
	// where Bound cannot work, and beside Bound or Stdin. On Windows every
	// command does so (Start).
	NotAfterUs bool
}

// ExecResult is the outcome of a command.
type ExecResult struct {
	Stdout    string
	Stderr    string
	ExitCode  int
	Duration  time.Duration
	TimedOut  bool
	Truncated bool
	PID       int // set for background commands
	// RefusedHosts are those a confined command was not let connect to.
	RefusedHosts []string
}

// Executor runs commands under isolation.
type Executor interface {
	// Name identifies the backend: "local", "docker", "none".
	Name() string
	// Exec runs a command and returns its result.
	Exec(ctx context.Context, req ExecRequest) (*ExecResult, error)
	// WriteFile writes a file inside the workspace.
	WriteFile(ctx context.Context, relPath string, data []byte) error
	// ReadFile reads a file inside the workspace.
	ReadFile(ctx context.Context, relPath string) ([]byte, error)
	// Close releases executor resources.
	Close() error
}

// Policy constrains what the executor permits.
type Policy struct {
	Workspace   string // absolute path of the session workspace
	Network     bool   // allow outbound network
	Hosts       Hosts  // with Network off, for the confined executor: see Confinement
	AllowHostFS bool   // allow paths outside Workspace
	CPULimit    string
	MemoryLimit string
	PidsLimit   int
	AllowedEnv  []string
	// Env is added to what a command gets, over the same names.
	Env map[string]string
	// Inherit gives commands the environment without its secrets (env.go);
	// otherwise they get AllowedEnv only. The docker executor never does.
	Inherit   bool
	SecretEnv []string // variables that hold a secret, whatever their name
	HiddenEnv []string // variables that no command gets, whoever names them
	Config    core.SandboxConfig
	// Replaced hears of files that lost their cover while a confined command
	// ran (uncovered.go).
	Replaced func(paths []string)
}
