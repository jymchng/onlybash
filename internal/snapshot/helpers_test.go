package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// env is a project, a data directory and a manager, cut off from the
// machine's git identity and config.
type env struct {
	t    *testing.T
	dir  string // the project
	data string
	m    *Manager
	mu   sync.Mutex
	gits []string // git commands started since the last reset
}

// gitHome is the environment that makes home git's.
func gitHome(home string) map[string]string {
	return map[string]string{
		"HOME":                    home,
		"XDG_CONFIG_HOME":         filepath.Join(home, "xdg"),
		"GIT_CONFIG_GLOBAL":       filepath.Join(home, "gitconfig"),
		"GIT_CONFIG_NOSYSTEM":     "1",
		"GIT_CEILING_DIRECTORIES": "",
	}
}

// TestMain gives all tests one empty home, which none may write to: they run
// in parallel, because starting git takes most of their time on Windows.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "snapshot-home-")
	if err != nil {
		panic(err)
	}
	for k, v := range gitHome(home) {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// newEnv is makeEnv for a test that runs in parallel with others.
func newEnv(t *testing.T) *env {
	t.Helper()
	t.Parallel()
	return makeEnv(t)
}

// ownHomeEnv is makeEnv for a test that writes git's own settings or measures
// time: it has a home of its own and runs alone.
func ownHomeEnv(t *testing.T) *env {
	t.Helper()
	for k, v := range gitHome(t.TempDir()) {
		t.Setenv(k, v)
	}
	return makeEnv(t)
}

func makeEnv(t *testing.T) *env {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	e := &env{t: t, dir: t.TempDir(), data: t.TempDir()}
	e.m = e.manager(DefaultLimits())
	return e
}

func (e *env) manager(l Limits) *Manager {
	m := New(e.data, l, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.onGit = func(args []string) {
		e.mu.Lock()
		e.gits = append(e.gits, verb(args))
		e.mu.Unlock()
	}
	return m
}

func (e *env) git(args ...string) string { e.t.Helper(); return gitIn(e.t, e.dir, args...) }

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// repo makes the project a git repository with files committed.
func (e *env) repo(files map[string]string) {
	e.t.Helper()
	e.git("init", "-q")
	for n, c := range files {
		e.write(n, c)
	}
	e.git("add", "-A")
	e.git("commit", "-q", "--allow-empty", "-m", "init")
}

func (e *env) path(name string) string { return filepath.Join(e.dir, filepath.FromSlash(name)) }

func (e *env) write(name, content string) {
	e.t.Helper()
	p := e.path(name)
	// The umask decides, as it does for restored files.
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o666); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) rm(name string) {
	e.t.Helper()
	if err := os.RemoveAll(e.path(name)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) read(name string) string {
	b, err := os.ReadFile(e.path(name))
	if err != nil {
		return "<" + errText(err) + ">"
	}
	return string(b)
}

func errText(err error) string {
	if os.IsNotExist(err) {
		return "absent"
	}
	return err.Error()
}

func (e *env) want(name, content string) {
	e.t.Helper()
	if got := e.read(name); got != content {
		e.t.Fatalf("%s = %q, want %q", name, got, content)
	}
}

const absent = "<absent>"

func (e *env) sessionDir(session string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Join(e.data, "sessions", session), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// turn runs edit as a turn of session in the project folder.
func (e *env) turn(session, id string, edit func()) *Record {
	e.t.Helper()
	return e.turnIn(e.dir, session, id, edit)
}

func (e *env) turnIn(dir, session, id string, edit func()) *Record {
	e.t.Helper()
	e.sessionDir(session)
	ctx := context.Background()
	t := e.m.Begin(ctx, session, id, dir, true)
	if t == nil {
		e.t.Fatalf("no turn: %s", e.m.Unsupported(dir))
	}
	if edit != nil {
		edit()
	}
	e.m.End(ctx, t)
	return e.record(session, id)
}

func (e *env) record(session, id string) *Record {
	e.t.Helper()
	recs, _, err := e.m.Records(session)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range recs {
		if r.ID == id {
			return r
		}
	}
	e.t.Fatalf("no record %s", id)
	return nil
}

func (e *env) restore(req Request) *Result {
	e.t.Helper()
	res, err := e.m.Restore(context.Background(), req)
	if err != nil {
		if ce, ok := err.(*ConflictError); ok {
			recs, _, _ := e.m.Records(req.Session)
			for _, r := range recs {
				e.t.Logf("%s: %+v", r.ID, r)
			}
			e.t.Fatalf("restore: %v: %+v", err, ce.Result.Conflicts)
		}
		e.t.Fatalf("restore: %v", err)
	}
	return res
}

func (e *env) conflicts(req Request) map[string]Conflict {
	e.t.Helper()
	before := tree(e.t, e.dir)
	_, err := e.m.Restore(context.Background(), req)
	ce, ok := err.(*ConflictError)
	if !ok {
		e.t.Fatalf("restore = %v, want conflicts", err)
	}
	if after := tree(e.t, e.dir); after != before {
		e.t.Fatalf("a refused restore wrote files:\n%s\n---\n%s", before, after)
	}
	out := map[string]Conflict{}
	for _, c := range ce.Result.Conflicts {
		out[c.Path] = c
	}
	return out
}

// tree describes every file below dir (contents, modes and times), without
// .git at the top.
func tree(t *testing.T, dir string) string { return describe(t, dir, false) }

func describe(t *testing.T, dir string, all bool) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if !all && rel == ".git" {
			return fs.SkipDir
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		sum := ""
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			sum, _ = os.Readlink(p)
		case fi.Mode().IsRegular():
			c, err := os.ReadFile(p)
			if err != nil {
				sum = "unreadable"
				break
			}
			h := sha256.Sum256(c)
			sum = hex.EncodeToString(h[:6])
		}
		b.WriteString(rel + " " + fi.Mode().String() + " " + sum)
		if all {
			b.WriteString(" " + fi.ModTime().Format(time.RFC3339Nano))
		}
		b.WriteByte('\n')
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func posixOnly(t *testing.T) {
	t.Helper()
	if !posixModes() {
		t.Skip("needs POSIX file modes and symlinks")
	}
}
