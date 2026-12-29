package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// HelperArg is the first argument that makes a binary act as the sandbox
// helper. Nothing else may: a binary that ignored it would run its normal
// work instead, unconfined.
const HelperArg = "__sandbox-exec"

// FileGuard is implemented by executors whose policy also governs the file
// tools, which run in the server and not under the kernel's limits. Paths
// are absolute; refusals wrap ErrDenied.
type FileGuard interface {
	CheckHostFile(path string, write bool) error
	ReadHostFile(path string) ([]byte, error)
	WriteHostFile(path string, data []byte) error
}

// Confined is the local executor with every command confined by the kernel.
type Confined struct {
	*Local
	box *box
}

var (
	_ Executor  = (*Confined)(nil)
	_ FileGuard = (*Confined)(nil)
)

// box confines the commands of one executor. The plan is made for each
// command, so that a repository created by one command is protected from the
// next.
type box struct {
	want   Confinement
	prober *Prober
}

// NewConfined returns a local executor whose commands run in the sandbox c
// describes. It fails when the sandbox cannot be enforced here, which it
// tries out first; no command ever runs unconfined instead.
func NewConfined(ctx context.Context, p Policy, c Confinement, prober *Prober) (*Confined, error) {
	if limits := UnenforcedForAgent("local", p.Config); len(limits) > 0 {
		return nil, errs.Errorf("sandbox: %s cannot be enforced for local commands; remove it from the agent or use the docker executor: %w", limits[0], ErrUnavailable)
	}
	switch c.Backend {
	case "":
		c.Backend = BackendAuto
	case BackendAuto, BackendLandlock:
	default:
		return nil, errs.Errorf("sandbox: backend %q: want %s or %s", c.Backend, BackendAuto, BackendLandlock)
	}
	switch c.ProtectGit {
	case "":
		c.ProtectGit = ProtectGitHooks
	case ProtectGitHooks, ProtectGitAll:
	default:
		return nil, errs.Errorf("sandbox: protectGit %q: want %s or %s", c.ProtectGit, ProtectGitHooks, ProtectGitAll)
	}
	if prober == nil {
		return nil, errs.Errorf("sandbox: no helper is configured: %w", ErrUnavailable)
	}
	b := &box{want: c, prober: prober}
	if _, err := b.plan(ctx, false); err != nil {
		return nil, err
	}
	l := NewLocal(p)
	l.box = b
	return &Confined{Local: l, box: b}, nil
}

// readOnly is c for a command that may only read. The project's folders are
// named, or one inside /tmp would stay writable.
func (c Confinement) readOnly() Confinement {
	c.Mode, c.Network, c.Hosts = ModeReadOnly, false, nil
	deny := append([]string{}, c.DenyWrite...)
	for _, d := range append(append([]string{c.Workspace}, c.ExtraDirs...), c.AllowWrite...) {
		if _, err := os.Stat(d); err == nil && !slices.Contains(c.TempDirs, filepath.Clean(d)) {
			deny = append(deny, d)
		}
	}
	c.DenyWrite = deny
	return c
}

// Confinement is what the executor was asked to enforce.
func (c *Confined) Confinement() Confinement { return c.box.want }

// plan resolves the policy as the file system is now and makes sure that it
// has been seen to work. readOnly narrows it to reading, without network.
func (b *box) plan(ctx context.Context, readOnly bool) (*Plan, error) {
	if !supported {
		return nil, errs.Errorf("sandbox: not supported on %s/%s (only linux/amd64 and linux/arm64); set sandbox.mode to \"off\" or use the docker executor: %w", runtime.GOOS, runtime.GOARCH, ErrMissing)
	}
	want := b.want
	if readOnly {
		want = want.readOnly()
	}
	// The test can fail for a moment: the computer is busy, or a file that
	// the plan names is replaced. Then it is planned and tried again.
	from := time.Now()
	for wait := 100 * time.Millisecond; ; wait *= 2 {
		p, err := want.Plan()
		if err != nil {
			return nil, err
		}
		err = b.prober.Check(ctx, p)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrMissing) || wait > time.Second || time.Since(from) > 10*time.Second {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// forFiles is c for the file tools, which ask by the permission rules and not
// by filesystem.ask.
func (c Confinement) forFiles() Confinement {
	c.Ask = nil
	return c
}

// CheckHostFile reports whether the policy lets a file tool use path.
func (c *Confined) CheckHostFile(path string, write bool) error {
	p, err := c.box.want.forFiles().Plan()
	if err != nil {
		return err
	}
	_, err = p.checkFile(path, write)
	return err
}

// checkFile resolves path and checks it.
func (p *Plan) checkFile(path string, write bool) (string, error) {
	real, _, _, err := realPath(path)
	if err != nil {
		return "", err
	}
	switch a := p.Access(real); {
	case a == AccessHidden:
		return "", errs.Errorf("the sandbox hides %s: %w", real, ErrDenied)
	case write && a != AccessWrite:
		return "", errs.Errorf("the sandbox keeps %s read-only: %w", real, ErrDenied)
	}
	return real, nil
}

// ReadHostFile reads path if the policy allows it. The check cannot be
// outrun by a command that swaps in a symbolic link meanwhile.
func (c *Confined) ReadHostFile(path string) ([]byte, error) {
	p, err := c.box.want.forFiles().Plan()
	if err != nil {
		return nil, err
	}
	real, err := p.checkFile(path, false)
	if err != nil {
		return nil, err
	}
	return readNoLinks(real)
}

// WriteHostFile writes path, creating missing folders, if the policy allows
// it; like ReadHostFile it never follows a link that appears after the check.
func (c *Confined) WriteHostFile(path string, data []byte) error {
	p, err := c.box.want.forFiles().Plan()
	if err != nil {
		return err
	}
	real, err := p.checkFile(path, true)
	if err != nil {
		return err
	}
	return writeNoLinks(real, data)
}

// ReadFile reads a workspace file under the policy.
func (c *Confined) ReadFile(ctx context.Context, relPath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := ResolvePath(c.root, relPath)
	if err != nil {
		return nil, err
	}
	return c.ReadHostFile(target)
}

// WriteFile writes a workspace file under the policy.
func (c *Confined) WriteFile(ctx context.Context, relPath string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := ResolvePath(c.root, relPath)
	if err != nil {
		return err
	}
	return c.WriteHostFile(target, data)
}

// Prober tries a plan out before its first command: the helper confines
// itself and attempts what must fail. Success is remembered for the prober's
// life, failure is not. One prober serves a whole server.
type Prober struct {
	helper []string
	probe  func(ctx context.Context, helper []string, p *Plan) error
	least  func(ctx context.Context, helper []string, p *Plan) error

	mu     sync.Mutex
	ok     map[string]bool
	worked map[string]bool // by kind: it is not missing here
}

// maxProbed bounds the remembered plans; past it they are tried again.
const maxProbed = 1024

// NewProber returns a prober using helper, the command that starts this
// program as the sandbox helper (see HelperCommand). The caller vouches that
// it does: the program must call RunHelper when HelperArg is its first
// argument, before anything else. Without a helper every check fails.
func NewProber(helper []string) *Prober {
	return &Prober{helper: helper, probe: probePlan, least: tryLeast, ok: map[string]bool{}, worked: map[string]bool{}}
}

// HelperCommand starts the running program as the helper.
func HelperCommand() []string { return []string{"/proc/self/exe", HelperArg} }

// Check returns nil once the plan is known to be enforced here.
func (p *Prober) Check(ctx context.Context, plan *Plan) error {
	if len(p.helper) == 0 {
		return errs.Errorf("sandbox: no helper is configured: %w", ErrMissing)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	k, kind := plan.key(), plan.kind()
	if p.ok[k] {
		return nil
	}
	if err := p.probe(ctx, p.helper, plan); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Whether there is none here says the smallest one, and only as
		// long as none has worked.
		m := missing{}
		if !p.worked[kind] {
			least := p.least(ctx, p.helper, plan)
			if errors.As(least, &m) {
				return unavailable(plan, m)
			}
			p.worked[kind] = least == nil
		}
		if errors.As(err, &m) {
			err = m.error
		}
		return unavailable(plan, err)
	}
	if len(p.ok) >= maxProbed {
		p.ok = map[string]bool{}
	}
	p.ok[k], p.worked[kind] = true, true
	return nil
}

// missing marks a cause that says that this computer has no sandbox.
type missing struct{ error }

func (m missing) Unwrap() error { return m.error }

// Reason is why there is no sandbox, without the advice that err has too.
func Reason(err error) string {
	if m := (missing{}); errors.As(err, &m) {
		return m.Error()
	}
	return err.Error()
}

// forNow is err of a command whose plan was tried before: the sandbox is here,
// so it did not start this once.
func forNow(p *Plan, err error) error {
	if m := (missing{}); errors.As(err, &m) {
		return unavailable(p, m.error)
	}
	return err
}

// unavailable explains a sandbox that does not work and what can be done.
func unavailable(p *Plan, cause error) error {
	if errors.Is(cause, ErrUnavailable) {
		return cause
	}
	choices := `use the docker executor, or set sandbox.mode to "off"`
	if p.Backend != BackendLandlock {
		choices = `allow them, set sandbox.backend to "landlock" (network off only; .git and .onlybash are then not protected and no file is hidden), ` + choices
	}
	if m := (missing{}); errors.As(cause, &m) {
		return errs.Errorf("the command sandbox does not work here, so nothing was run: %w. Choices: %s (%w)", cause, choices, ErrMissing)
	}
	return errs.Errorf("the command sandbox could not be started for sure, so nothing was run: %w. Try again; if it stays so: %s (%w)", cause, choices, ErrUnavailable)
}

// kind is what the system must have for the plan. The network asks for a newer
// Landlock.
func (p *Plan) kind() string {
	if p.Network {
		return p.Backend + " network"
	}
	return p.Backend
}
