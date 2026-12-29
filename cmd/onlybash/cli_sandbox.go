package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/server"
)

func init() {
	subcommands["sandbox"] = runSandbox
	// main handles it before the command line is parsed.
	subcommands[sandbox.HelperArg] = func(args []string, _, _ io.Writer) int { return sandbox.RunHelper(args) }
}

const sandboxUsage = `Usage:
  onlybash sandbox [--mode read-only|workspace-write] -- CMD [ARG…]

Runs one command in the current folder as an agent's command would run under
settings "sandbox", and returns its exit code. --mode overrides sandbox.mode;
the other sandbox settings apply. Without --mode and with the sandbox off, it
uses workspace-write. The command gets no input, and its environment is an
agent's: PATH only.

  onlybash sandbox -- sh -c 'touch ~/x'       # refused
  onlybash sandbox --mode read-only -- make   # what would it write?`

// sandboxOutputCap bounds each of the command's streams.
const sandboxOutputCap = 64 << 20

func runSandbox(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sandbox", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	mode := fs.String("mode", "", "")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stdout, sandboxUsage)
		return exitOK
	} else if err != nil {
		return usageError(stderr, "%v\n\n%s", err, sandboxUsage)
	}
	if fs.NArg() == 0 {
		return usageError(stderr, "no command given\n\n%s", sandboxUsage)
	}
	// Read before Load exports a project's "env".
	set, err := config.SandboxSettingIn([]string{"."})
	if err != nil {
		return fail(stderr, err)
	}
	st := config.SandboxSettings{Mode: sandbox.ModeWorkspaceWrite}
	if set != nil {
		st = *set
	}
	if *mode != "" {
		st.Mode = *mode
	}
	cfg, err := config.Load()
	if err != nil {
		return fail(stderr, err)
	}
	wd, err := os.Getwd()
	if err != nil {
		return fail(stderr, err)
	}
	if err := st.Close(wd, nil); err != nil {
		return fail(stderr, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	hosts := server.SandboxHosts(&st, cfg.SandboxNet)
	ex, err := server.ConfinedExecutor(ctx, &st, sandbox.Policy{Workspace: wd, Network: cfg.SandboxNet && hosts == nil, Hosts: hosts, Inherit: true, SecretEnv: cfg.SecretEnv()}, nil, cfg.DataDir, sandbox.NewProber(sandbox.HelperCommand()))
	if err != nil {
		return fail(stderr, err)
	}
	defer func() { _ = ex.Close() }()
	res, err := ex.Exec(ctx, sandbox.ExecRequest{Command: "exec " + quoteArgs(fs.Args()), Timeout: 24 * time.Hour, MaxOutput: sandboxOutputCap})
	if err != nil {
		return fail(stderr, err)
	}
	_, _ = io.WriteString(stdout, res.Stdout)
	_, _ = io.WriteString(stderr, res.Stderr)
	return res.ExitCode
}

// quoteArgs makes one shell line that is exactly args.
func quoteArgs(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}

// trySandbox runs the settings' sandbox once in an empty folder.
func trySandbox(ctx context.Context, st *config.Settings) error {
	dir, err := os.MkdirTemp("", "onlybash-doctor-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	dataDir := firstNonEmptyStr(os.Getenv("ONLYBASH_DATA_DIR"), st.DataDir, config.Home())
	hosts := server.SandboxHosts(st.Sandbox, st.SandboxNetworkOn())
	ex, err := server.ConfinedExecutor(ctx, st.Sandbox, sandbox.Policy{Workspace: dir, Network: st.SandboxNetworkOn() && hosts == nil, Hosts: hosts}, nil, dataDir, sandbox.NewProber(sandbox.HelperCommand()))
	if err != nil {
		return err
	}
	return ex.Close()
}

// sandboxTest says what the error of trySandbox means for commands, and what
// is to be done about it.
func sandboxTest(st *config.Settings, err error) (result, issue string) {
	switch {
	case err == nil:
		return "commands are confined", ""
	case errors.Is(err, sandbox.ErrMissing) && st.Sandbox.MayBeMissing():
		return "failed, and commands run WITHOUT the sandbox", "commands run without the sandbox: " + sandbox.Reason(err) + ". To have them refused instead, set sandbox.failIfUnavailable"
	}
	return "failed, so no command can run", err.Error()
}
