package plugins

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/netenv"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Source says where a plugin or marketplace comes from.
type Source struct {
	// Kind is "folder" (copied as it is) or "git".
	Kind string `json:"kind"`
	// Location is the folder, or the repository's URL or local path.
	Location string `json:"location"`
	// Ref is a branch or tag, SHA a full commit id (git only).
	Ref string `json:"ref,omitempty"`
	SHA string `json:"sha,omitempty"`
	// Subdir is the plugin's folder inside Location.
	Subdir string `json:"subdir,omitempty"`
}

// Source kinds.
const (
	KindFolder = "folder"
	KindGit    = "git"
)

func (s Source) String() string {
	out := s.Location
	if s.Subdir != "" {
		out += " (folder " + s.Subdir + ")"
	}
	if s.Ref != "" {
		out += " at " + s.Ref
	}
	return Clean(out)
}

// sameOrigin reports whether two sources name the same plugin, whatever
// commit each is pinned to.
func (s Source) sameOrigin(o Source) bool {
	return s.Kind == o.Kind && s.Location == o.Location && s.Subdir == o.Subdir
}

// local reports a source on this machine.
func (s Source) local() bool { return s.Kind == KindFolder || filepath.IsAbs(s.Location) }

var (
	githubRE = lazyregexp.New(`^([A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.][A-Za-z0-9._-]{0,99})$`)
	scpRE    = lazyregexp.New(`^[A-Za-z0-9_][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9.-]*:[^-\s:][^\s]*$`)
	refRE    = lazyregexp.New(`^[A-Za-z0-9_][A-Za-z0-9._/+-]{0,199}$`)
	shaRE    = lazyregexp.New(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	hostRE   = lazyregexp.New(`^[A-Za-z0-9\[][A-Za-z0-9.:\]-]*$`)
	userRE   = lazyregexp.New(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

// GitURL checks a repository address: https or ssh, never with a password,
// and nothing git could take for an option or another transport. GitHub's
// owner/repo form becomes its https URL.
func GitURL(s string) (string, error) {
	if strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", errs.Errorf("invalid repository address %q", Clean(s))
	}
	if githubRE.MatchString(s) {
		return "https://github.com/" + strings.TrimSuffix(s, ".git") + ".git", nil
	}
	if scpRE.MatchString(s) && !strings.Contains(s, "::") {
		return s, nil
	}
	u, err := url.Parse(s)
	if err != nil || !strings.Contains(s, "://") {
		return "", errs.Errorf("invalid repository address %q (want https://, ssh://, git@host:path or owner/repo)", Clean(s))
	}
	if u.Scheme != "https" && u.Scheme != "ssh" {
		return "", errs.Errorf("%s:// is not allowed for plugins; use https or ssh", Clean(u.Scheme))
	}
	if !hostRE.MatchString(u.Host) || strings.Contains(s, "::") {
		return "", errs.Errorf("invalid host in %q", Clean(u.Redacted()))
	}
	if u.User != nil {
		if _, pw := u.User.Password(); pw || u.Scheme == "https" {
			return "", errors.New("do not put credentials in the address; git's own credential helper or an SSH key is used")
		}
		if !userRE.MatchString(u.User.Username()) {
			return "", errors.New("invalid user name in the address")
		}
	}
	return s, nil
}

func checkRef(ref string) error {
	if ref != "" && (!refRE.MatchString(ref) || strings.Contains(ref, "..")) {
		return errs.Errorf("invalid branch, tag or commit %q", Clean(ref))
	}
	return nil
}

// ParseSource reads what a person typed: a folder (./x, /x, ~/x), a
// repository URL, or owner/repo; "#ref" (or "@ref" after owner/repo) picks a
// branch or tag. Relative folders resolve from cwd.
func ParseSource(arg, cwd string) (Source, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" || strings.HasPrefix(arg, "-") {
		return Source{}, errs.Errorf("invalid source %q", Clean(arg))
	}
	if strings.HasPrefix(arg, ".") || strings.HasPrefix(arg, "~/") || arg == "~" || filepath.IsAbs(arg) || filepath.VolumeName(arg) != "" {
		return folderSource(arg, cwd)
	}
	loc, ref, _ := strings.Cut(arg, "#")
	if ref == "" {
		if repo, r, ok := strings.Cut(loc, "@"); ok && githubRE.MatchString(repo) {
			loc, ref = repo, r
		}
	}
	if !strings.ContainsAny(loc, "/:") {
		return Source{}, errs.Errorf("%q is not a source; use ./folder, owner/repo, a repository URL, or name@marketplace", Clean(arg))
	}
	u, err := GitURL(loc)
	if err != nil {
		return Source{}, err
	}
	return gitSource(u, ref)
}

func gitSource(loc, ref string) (Source, error) {
	if err := checkRef(ref); err != nil {
		return Source{}, err
	}
	s := Source{Kind: KindGit, Location: loc, Ref: ref}
	if shaRE.MatchString(ref) {
		s.Ref, s.SHA = "", ref
	}
	return s, nil
}

func folderSource(arg, cwd string) (Source, error) {
	abs := func(p string) string {
		if p == "~" || strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, strings.TrimPrefix(p[1:], "/"))
			}
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		return filepath.Clean(p)
	}
	isDir := func(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }
	if p := abs(arg); isDir(p) {
		if isFile(filepath.Join(p, "HEAD")) && isDir(filepath.Join(p, "objects")) && isDir(filepath.Join(p, "refs")) {
			return gitSource(p, "") // a bare repository
		}
		return Source{Kind: KindFolder, Location: p}, nil
	}
	if p, ref, ok := strings.Cut(arg, "#"); ok && isDir(abs(p)) {
		return gitSource(abs(p), ref)
	}
	return Source{}, errs.Errorf("no such folder: %s", Clean(abs(arg)))
}

func isFile(p string) bool { st, err := os.Stat(p); return err == nil && st.Mode().IsRegular() }

// relDir checks a folder named by a marketplace: relative, inside it.
func relDir(p string) (string, error) {
	c := strings.TrimSuffix(strings.TrimPrefix(p, "./"), "/")
	if c == "" || c == "." {
		return "", nil
	}
	if !safePath(c) {
		return "", errs.Errorf("path %q leaves its folder or is invalid", Clean(p))
	}
	return c, nil
}

// fetch places the source's files in the empty folder dst and returns the
// commit ("" for a plain folder) and what was left out. only, when set,
// limits a git source to these paths.
func fetch(ctx context.Context, s Source, dst string, only ...string) (commit string, skipped []string, err error) {
	if s.Kind == KindGit {
		return fetchGit(ctx, s, dst, only)
	}
	root, err := os.OpenRoot(s.Location)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	if s.Subdir != "" {
		sub, err := root.OpenRoot(filepath.FromSlash(s.Subdir))
		if err != nil {
			return "", nil, errs.Errorf("plugin folder: %w", err)
		}
		defer sub.Close()
		root = sub
	}
	skipped, err = copyTree(ctx, root, dst)
	return "", skipped, err
}

// git runs git with the user's hooks, filters, prompts and unusual
// transports out of the picture.
type git struct {
	dir   string   // the scratch repository
	local bool     // allow the file transport
	net   []string // the company network's variables, see netenv.Git
}

func (g git) command(ctx context.Context, args ...string) *exec.Cmd {
	file := "never"
	if g.local {
		file = "always"
	}
	base := []string{
		"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.askPass=",
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always",
		"-c", "protocol.file.allow=" + file,
		"-c", "submodule.recurse=false", "-c", "fetch.recurseSubmodules=false",
		"-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "http.followRedirects=initial",
	}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Dir = g.dir
	sandbox.KillAll(cmd) // what git started would go on writing
	// The caller's GIT_* could point git at another repository or widen the
	// allowed transports; only its TLS and SSH choices are kept.
	ssh := "ssh"
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		switch {
		case k == "GIT_SSH_COMMAND" && v != "":
			ssh = v
		case strings.HasSuffix(k, "_CLIENT_KEY_PASSPHRASE"): // git has no use for it
		case k == "SSH_ASKPASS", strings.HasPrefix(k, "GIT_") && !strings.HasPrefix(k, "GIT_SSL_"):
		default:
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "SSH_ASKPASS_REQUIRE=never",
		"GIT_SSH_COMMAND="+ssh+" -oBatchMode=yes", "LC_ALL=C")
	cmd.Env = append(cmd.Env, g.net...)
	return cmd
}

func (g git) run(ctx context.Context, args ...string) (string, error) {
	out, errb := gitOut{}, gitOut{}
	cmd := g.command(ctx, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errs.Errorf("git: %w", context.Cause(ctx))
		}
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("git is not installed")
		}
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 600 {
			msg = msg[:600]
		}
		lines := strings.Split(msg, "\n")
		for i := range lines {
			lines[i] = Clean(lines[i])
		}
		text := strings.Join(lines, "; ")
		if hint := netenv.GitHint(text); hint != "" {
			text = strings.TrimRight(text, ".") + ". " + hint
		}
		return "", errs.Errorf("git %s: %s", args[0], text)
	}
	return strings.TrimSpace(out.String()), nil
}

// scratchPrefix begins the name of a download's folder.
const scratchPrefix = "git-"

// fetchGit downloads one commit into a scratch repository and writes its
// files from the object store. Nothing is checked out.
func fetchGit(ctx context.Context, s Source, dst string, only []string) (string, []string, error) {
	if !filepath.IsAbs(s.Location) {
		if _, err := GitURL(s.Location); err != nil {
			return "", nil, err
		}
	}
	if err := checkRef(s.Ref); err != nil {
		return "", nil, err
	}
	if s.SHA != "" && !shaRE.MatchString(s.SHA) {
		return "", nil, errs.Errorf("invalid commit %q (want the full id)", Clean(s.SHA))
	}
	scratch, err := os.MkdirTemp(filepath.Dir(dst), scratchPrefix)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = disk.RemoveAll(scratch) }() // git may have been ended a moment ago
	ctx, cancel := context.WithTimeoutCause(ctx, gitTimeout, errs.Errorf("timed out after %s", gitTimeout))
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go limitDir(ctx, scratch, maxFetchBytes, stop)

	g := git{dir: scratch, local: filepath.IsAbs(s.Location)}
	if _, err := g.run(ctx, "init", "--quiet", "--bare", "--template=", "."); err != nil {
		return "", nil, err
	}
	if !g.local {
		ownCA := false
		if netenv.ExtraCA() {
			_, err := g.run(ctx, "config", "--get-regexp", `^http\..*sslca(info|path)$`)
			ownCA = err == nil
		}
		g.net = netenv.Git(scratch, ownCA)
	}
	want := s.SHA
	if want == "" {
		want = s.Ref
	}
	if want == "" {
		want = "HEAD"
	}
	get := func(rev string) error {
		_, err := g.run(ctx, "fetch", "--quiet", "--depth=1", "--no-tags", "--no-recurse-submodules", "--end-of-options", s.Location, rev)
		return err
	}
	if err := get(want); err != nil {
		// Some servers only serve named refs; the commit is checked below.
		if s.SHA == "" || ctx.Err() != nil {
			return "", nil, err
		}
		alt := s.Ref
		if alt == "" {
			alt = "HEAD"
		}
		if get(alt) != nil {
			return "", nil, err
		}
	}
	commit, err := g.run(ctx, "rev-parse", "--verify", "--quiet", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", nil, err
	}
	if s.SHA != "" && commit != s.SHA {
		return "", nil, errs.Errorf("the repository no longer offers commit %s (it is at %s)", s.SHA[:12], commit[:12])
	}
	skipped, err := g.extract(ctx, commit, s.Subdir, dst, only)
	return commit, skipped, err
}

// limitDir cancels a download that fills the disk.
func limitDir(ctx context.Context, dir string, most int64, stop context.CancelCauseFunc) {
	t := time.NewTicker(50 * time.Millisecond) // a quick line brings many MB in a moment
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		var n int64
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				// Not d.Info: on Windows a folder lists a file that is being
				// written with the size it had when it was opened.
				if st, err := os.Lstat(p); err == nil {
					n += st.Size()
				}
			}
			return nil
		})
		if n > most {
			stop(errs.Errorf("the repository is larger than %d MiB", most>>20))
			return
		}
	}
}

type blob struct {
	path, oid string
	size      int64
	exec      bool
}

func (g git) extract(ctx context.Context, commit, subdir, dst string, only []string) (skipped []string, err error) {
	cmd := g.command(ctx, "ls-tree", "-r", "-z", "-l", "--full-tree", commit+":"+subdir)
	listing, err := cmd.Output()
	if err != nil {
		if subdir != "" {
			return nil, errs.Errorf("no folder %q in the repository", Clean(subdir))
		}
		return nil, errs.Errorf("git ls-tree: %w", err)
	}
	var blobs []blob
	var b budget
	for _, line := range strings.Split(string(listing), "\x00") {
		if line == "" {
			continue
		}
		meta, p, _ := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if len(f) != 4 {
			return nil, errors.New("git ls-tree: unexpected output")
		}
		if len(only) > 0 {
			keep := false
			for _, o := range only {
				keep = keep || o == p
			}
			if !keep {
				continue
			}
		}
		switch {
		case f[0] == "120000":
			skipped = append(skipped, p+" (symlink)")
			continue
		case f[1] != "blob":
			skipped = append(skipped, p+" (submodule)")
			continue
		case !safePath(p):
			skipped = append(skipped, p+" (unusable name)")
			continue
		}
		size, err := strconv.ParseInt(f[3], 10, 64)
		if err != nil {
			return nil, errs.Errorf("git ls-tree: size %q", f[3])
		}
		if err := b.add(size); err != nil {
			return nil, err
		}
		blobs = append(blobs, blob{path: p, oid: f[2], size: size, exec: f[0] == "100755"})
	}
	if len(blobs) == 0 {
		return skipped, nil
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var ids strings.Builder
	for _, x := range blobs {
		ids.WriteString(x.oid + "\n")
	}
	cat := g.command(ctx, "cat-file", "--batch")
	cat.Stdin = strings.NewReader(ids.String())
	out, err := cat.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cat.Start(); err != nil {
		return nil, err
	}
	r := bufio.NewReader(out)
	err = func() error {
		for _, x := range blobs {
			head, err := r.ReadString('\n')
			if err != nil {
				return errs.Errorf("git cat-file: %w", err)
			}
			if head != fmt.Sprintf("%s blob %d\n", x.oid, x.size) {
				return errs.Errorf("git cat-file: unexpected reply for %s", Clean(x.path))
			}
			if err := writeFile(root, x.path, x.exec, io.LimitReader(r, x.size), x.size); err != nil {
				return err
			}
			if _, err := r.Discard(1); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		cancel()
		_ = cat.Wait()
		return nil, err
	}
	return skipped, cat.Wait()
}
