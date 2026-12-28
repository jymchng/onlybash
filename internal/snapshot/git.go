package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// gitCall is one git command.
type gitCall struct {
	dir   string // working directory
	args  []string
	env   []string // added to the cleaned environment
	stdin io.Reader
	// project keeps the person's own git config (global and system) in
	// view. Only the read-only questions about the project use it.
	project bool
}

// gitError is a failed git command.
type gitError struct {
	args   []string
	code   int
	stderr string
	err    error
}

func (e *gitError) Error() string {
	msg := strings.TrimSpace(e.stderr)
	if msg == "" {
		msg = e.err.Error()
	}
	return "git " + verb(e.args) + ": " + firstLine(msg)
}

// verb is the git command in args, past the options before it.
func verb(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i]
		}
	}
	return ""
}

func (e *gitError) Unwrap() error { return e.err }

func exitCode(err error) int {
	var ge *gitError
	if errors.As(err, &ge) {
		return ge.code
	}
	return -1
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// cleanEnv is the daemon's environment without inherited GIT_* variables
// (a GIT_DIR or GIT_INDEX_FILE there would point commands at the wrong
// repository), plus fixed answers for everything git would ask about.
func cleanEnv(project bool, extra []string) []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		up := strings.ToUpper(name)
		if strings.HasPrefix(up, "GIT_") {
			keep := project && (up == "GIT_CONFIG_GLOBAL" || up == "GIT_CONFIG_SYSTEM" || up == "GIT_CONFIG_NOSYSTEM")
			if !keep {
				continue
			}
		}
		if up == "LC_ALL" || up == "LANGUAGE" {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_LITERAL_PATHSPECS=1", "GIT_OPTIONAL_LOCKS=0")
	if !project {
		env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	}
	return append(env, extra...)
}

func (m *Manager) command(ctx context.Context, c gitCall) (*exec.Cmd, *bytes.Buffer) {
	if m.onGit != nil {
		m.onGit(c.args)
	}
	cmd := exec.CommandContext(ctx, m.git, c.args...)
	cmd.Dir = c.dir
	cmd.Env = cleanEnv(c.project, c.env)
	cmd.Stdin = c.stdin
	// A child git started must not keep the pipes, and the caller, waiting.
	cmd.WaitDelay = 500 * time.Millisecond
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	return cmd, stderr
}

// run runs git and returns its output and what it said on stderr.
func (m *Manager) run(ctx context.Context, c gitCall) (string, string, error) {
	cmd, stderr := m.command(ctx, c)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", stderr.String(), errs.Errorf("git %s: %w", verb(c.args), ctx.Err())
		}
		code := -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
		return out.String(), stderr.String(), &gitError{args: c.args, code: code, stderr: stderr.String(), err: err}
	}
	return out.String(), stderr.String(), nil
}

// splitZ splits NUL-terminated output.
func splitZ(s string) []string {
	s = strings.TrimSuffix(s, "\x00")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}

// joinZ is the NUL-terminated list git reads from stdin.
func joinZ(paths []string) io.Reader {
	var b calls.Builder
	for _, p := range paths {
		b.WriteString(p)
		b.WriteByte(0)
	}
	return strings.NewReader(b.String())
}

// quoteAlternate writes a path for GIT_ALTERNATE_OBJECT_DIRECTORIES, always
// in git's C-style quotes so a path may hold the list separator.
func quoteAlternate(p string) string {
	var b calls.Builder
	b.WriteByte('"')
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// project is a folder snapshots are taken of.
type project struct {
	Dir    string // the folder, symlinks resolved
	Root   string // the git top level, or Dir without git
	Prefix string // Dir inside Root: "" or "sub/dir"
	Key    string // names the store

	objects  string // the project's object store ("" without git)
	format   string // its object format
	head     string // tree of HEAD ("" with no commit)
	excludes []byte // madeByTools, the person's core.excludesFile, then info/exclude
}

// maxExcludes bounds the ignore files read from outside the project.
const maxExcludes = 1 << 20

// resolve finds a folder's repository. It only asks git questions.
func (m *Manager) resolve(ctx context.Context, dir string) (*project, error) {
	tctx, cancel := context.WithTimeout(ctx, m.limits.Time)
	defer cancel()
	p, err := m.lookUp(tctx, dir)
	if tctx.Err() != nil && ctx.Err() == nil {
		// Also when only the person's ignore file is not known: a snapshot
		// must not take the files it leaves out.
		return nil, errs.Errorf("%w (%s)", errTooSlow, m.limits.Time)
	}
	return p, err
}

func (m *Manager) lookUp(ctx context.Context, dir string) (*project, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, errs.Errorf("resolve project folder: %w", err)
	}
	if real, err = filepath.Abs(real); err != nil {
		return nil, errs.Errorf("resolve project folder: %w", err)
	}
	p := &project{Dir: real, Root: real, format: "sha1"}
	ask := func(args ...string) (string, error) {
		out, _, err := m.run(ctx, gitCall{dir: real, args: args, project: true})
		return out, err
	}
	out, err := ask("rev-parse", "--show-toplevel", "--show-prefix", "--git-path", "objects", "--git-path", "info/exclude", "--show-object-format")
	if err != nil {
		var ge *gitError
		if errors.As(err, &ge) && strings.Contains(ge.stderr, "not a git repository") {
			p.Key = storeKey(p.Root)
			p.excludes = m.ignoreRules(ctx, real)
			return p, nil
		}
		// A repository git refuses to read (its owner is someone else, say)
		// must not be mistaken for a plain folder.
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 5 {
		return nil, errors.New("unsupported repository path")
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	abs := func(s string) string {
		s = filepath.FromSlash(s)
		if !filepath.IsAbs(s) {
			s = filepath.Join(real, s)
		}
		return filepath.Clean(s)
	}
	p.Root = abs(lines[0])
	p.Prefix = strings.TrimSuffix(lines[1], "/")
	p.objects = abs(lines[2])
	p.format = lines[4]
	p.Key = storeKey(p.Root)
	p.excludes = m.ignoreRules(ctx, real)
	if info := readLimited(abs(lines[3])); len(info) > 0 {
		if len(p.excludes) > 0 {
			p.excludes = append(p.excludes, '\n')
		}
		p.excludes = append(p.excludes, info...)
	}
	if out, err := ask("rev-parse", "--verify", "--quiet", "HEAD^{tree}"); err == nil {
		p.head = strings.TrimSpace(out)
	} else if ctx.Err() != nil {
		return nil, err
	}
	return p, nil
}

// ignoreRules are the rules that count besides .gitignore: ours for what
// tools make, then the person's own. Git goes by the last that matches, so
// the person's, and every .gitignore, can take one of ours back.
func (m *Manager) ignoreRules(ctx context.Context, dir string) []byte {
	return append([]byte(madeByTools), m.personExcludes(ctx, dir)...)
}

// personExcludes reads the person's own ignore file: core.excludesFile, or
// git's default place for it.
func (m *Manager) personExcludes(ctx context.Context, dir string) []byte {
	out, _, err := m.run(ctx, gitCall{dir: dir, args: []string{"config", "--type=path", "--get", "core.excludesFile"}, project: true})
	path := strings.TrimSpace(out)
	if err != nil {
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			home, herr := os.UserHomeDir()
			if herr != nil {
				return nil
			}
			base = filepath.Join(home, ".config")
		}
		path = filepath.Join(base, "git", "ignore")
	}
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return readLimited(path)
}

func readLimited(path string) []byte {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxExcludes {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return b
}

// posixModes reports whether the platform has executable bits and symlinks
// git can trust.
func posixModes() bool { return runtime.GOOS != "windows" }
