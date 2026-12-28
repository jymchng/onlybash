package tui

// What /diff compares: the repositories of the conversation, the patches git
// makes of them and how a patch is read. The panel is diff_panel.go.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// What the changes are compared with; ctrl+x b goes through them.
const (
	diffSession     = "session"     // the files as the conversation found them
	diffUncommitted = "uncommitted" // the last commit
	diffBranch      = "branch"      // where the branch left the default branch
)

var diffBases = []string{diffSession, diffUncommitted, diffBranch}

const (
	diffTimeout   = 30 * time.Second
	diffLimit     = 4 << 20   // bytes of one patch
	diffNewFile   = 256 << 10 // a larger untracked file is only named
	diffUntracked = 500       // untracked files that are read
	diffRepos     = 12
)

// diffFile is one changed file.
type diffFile struct {
	path     string
	was      string // its old name
	state    string // new, deleted, renamed, binary …; "" when changed
	add, del int
	lines    []string // from the first @@ on
	head     []string // before it
	before   bool     // changed before the conversation began
	code     *diffCode
}

// text is the file's part of the patch.
func (f *diffFile) text() string { return strings.Join(slices.Concat(f.head, f.lines), "\n") + "\n" }

// capBuffer keeps the first limit bytes.
type capBuffer struct {
	bytes.Buffer
	limit int
	full  bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.limit - c.Len(); len(p) > room {
		c.Buffer.Write(p[:room])
		c.full = true
		return room, errors.New("enough")
	}
	return c.Buffer.Write(p)
}

// diffGit runs one git command that only reads. No program that the
// repository names is run: no fsmonitor, diff driver or textconv.
func diffGit(ctx context.Context, dir string, args ...string) (out string, cut bool, err error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-c", "core.quotePath=false"}, args...)...)
	cmd.Dir, cmd.Env = dir, append(envvar.WithoutTelemetry(os.Environ()), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	b := capBuffer{limit: diffLimit}
	cmd.Stdout, cmd.Stderr = &b, &stderr
	err = cmd.Run()
	if b.full {
		return b.String(), true, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return b.String(), false, errs.Errorf("git %s: %s", args[0], cmp.Or(firstLine(strings.TrimSpace(stderr.String())), err.Error()))
	}
	return b.String(), false, nil
}

func diffGitLine(ctx context.Context, dir string, args ...string) string {
	out, _, err := diffGit(ctx, dir, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// diffRepositories are the roots of the conversation's repositories: of the
// folder it is in, or else of those directly in it, and of the added ones.
func diffRepositories(ctx context.Context, dir string, added []string) []string {
	var roots []string
	add := func(d string) bool {
		root := diffGitLine(ctx, d, "rev-parse", "--show-toplevel")
		if root == "" {
			return false
		}
		root = filepath.FromSlash(root)
		if len(roots) < diffRepos && !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
		return true
	}
	if !add(dir) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			sub := filepath.Join(dir, e.Name())
			if _, err := os.Lstat(filepath.Join(sub, ".git")); e.IsDir() && err == nil {
				add(sub)
			}
		}
	}
	for _, d := range added {
		if !filepath.IsAbs(d) {
			d = filepath.Join(dir, d)
		}
		add(d)
	}
	return roots
}

// diffAgainst finds the commit a base stands for; note says what it is, or
// why there is nothing to compare with.
func diffAgainst(ctx context.Context, root, base string) (commit, note string) {
	head := diffGitLine(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	if head == "" { // no commit yet: everything is new
		return diffGitLine(ctx, root, "hash-object", "-t", "tree", "--stdin"), "no commits yet"
	}
	if base != diffBranch {
		return head, ""
	}
	from := diffGitLine(ctx, root, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	for _, b := range []string{"origin/main", "origin/master", "main", "master"} {
		if from != "" {
			break
		}
		if diffGitLine(ctx, root, "rev-parse", "--verify", "--quiet", b+"^{commit}") != "" {
			from = b
		}
	}
	if from == "" {
		return "", "No default branch found (origin's, main or master)."
	}
	at := diffGitLine(ctx, root, "merge-base", from, "HEAD")
	if at == "" {
		return "", "This branch has no commit in common with " + from + "."
	}
	return at, "since it left " + from
}

// readRepository is the working tree of root against a base.
func readRepository(ctx context.Context, root, base string) (files []diffFile, note string, cut bool, err error) {
	commit, note := diffAgainst(ctx, root, base)
	if commit == "" {
		return nil, note, false, nil
	}
	patch, cut, err := diffGit(ctx, root, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", "-M",
		"--src-prefix=a/", "--dst-prefix=b/", commit, "--")
	if err != nil {
		return nil, "", false, err
	}
	if cut {
		patch = snapshot.CutPatch(patch)
	}
	files = parsePatch(patch)
	names, _, err := diffGit(ctx, root, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, "", false, err
	}
	n := 0
	for name := range strings.SplitSeq(names, "\x00") {
		if name == "" || strings.HasSuffix(name, "/") { // a repository in it
			continue
		}
		if n++; n > diffUntracked {
			cut = true
			break
		}
		files = append(files, newDiffFile(root, name))
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].path < files[j].path })
	return files, note, cut, nil
}

// newDiffFile is an untracked file as a patch shows it.
func newDiffFile(root, name string) diffFile {
	f := diffFile{path: name, state: "new", head: []string{"diff --git a/" + name + " b/" + name, "new file", "--- /dev/null", "+++ b/" + name}}
	file := filepath.Join(root, filepath.FromSlash(name))
	info, err := os.Lstat(file)
	switch {
	case err != nil || !info.Mode().IsRegular():
		return f
	case info.Size() > diffNewFile:
		f.state = "new, too large to show"
		return f
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return f
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		f.state = "new, binary"
		return f
	}
	if len(data) == 0 {
		return f
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	f.add = len(lines)
	f.lines = append(f.lines, "@@ -0,0 +1,"+strconv.Itoa(len(lines))+" @@")
	for _, l := range lines {
		f.lines = append(f.lines, "+"+l)
	}
	return f
}

// parsePatch reads a git patch made with the prefixes a/ and b/.
func parsePatch(patch string) []diffFile {
	var files []diffFile
	var f *diffFile
	oldLeft, newLeft := 0, 0 // lines the hunk still has
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		if oldLeft > 0 || newLeft > 0 {
			f.lines = append(f.lines, line)
			switch {
			case strings.HasPrefix(line, "+"):
				f.add++
				newLeft--
			case strings.HasPrefix(line, "-"):
				f.del++
				oldLeft--
			case !strings.HasPrefix(line, `\`): // "\ No newline at end of file"
				oldLeft, newLeft = oldLeft-1, newLeft-1
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
			files = append(files, diffFile{path: gitName(rest), head: []string{line}})
			f = &files[len(files)-1]
			continue
		}
		if f == nil {
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			oldLeft, newLeft = hunkSize(line)
			f.lines = append(f.lines, line)
			continue
		}
		if len(f.lines) > 0 {
			f.lines = append(f.lines, line)
			continue
		}
		f.head = append(f.head, line)
		switch {
		case strings.HasPrefix(line, "new file"):
			f.state = "new"
		case strings.HasPrefix(line, "deleted file"):
			f.state = "deleted"
		case strings.HasPrefix(line, "Binary files "):
			f.state = strings.TrimPrefix(f.state+", binary", ", ")
		case strings.HasPrefix(line, "rename from "):
			f.was, f.state = unquoteGit(strings.TrimPrefix(line, "rename from ")), "renamed"
		case strings.HasPrefix(line, "rename to "):
			f.path = unquoteGit(strings.TrimPrefix(line, "rename to "))
		case strings.HasPrefix(line, "+++ b/"), strings.HasPrefix(line, `+++ "b/`):
			f.path = strings.TrimPrefix(unquoteGit(strings.TrimSuffix(strings.TrimPrefix(line, "+++ "), "\t")), "b/")
		case strings.HasPrefix(line, "old mode "):
			f.state = "mode"
		}
	}
	return files
}

// hunkSize reads "@@ -a,b +c,d @@".
func hunkSize(line string) (old, now int) {
	f := strings.Fields(line)
	if len(f) < 3 {
		return 0, 0
	}
	count := func(s string) int {
		_, n, ok := strings.Cut(s, ",")
		if !ok {
			return 1
		}
		i, _ := strconv.Atoi(n)
		return i
	}
	return count(f[1]), count(f[2])
}

// gitName is the file of "a/name b/name", both the same.
func gitName(s string) string {
	if strings.HasPrefix(s, `"`) {
		if q, err := strconv.QuotedPrefix(s); err == nil {
			return strings.TrimPrefix(unquoteGit(q), "a/")
		}
	}
	if n := len(s) / 2; len(s) > 5 {
		return strings.TrimPrefix(s[:n], "a/")
	}
	return s
}

func unquoteGit(s string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}

// diffNoise reports a test or generated file, which the list folds away.
func diffNoise(name string) bool {
	base := path.Base(name)
	if slices.Contains([]string{"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "go.sum", "Cargo.lock", "poetry.lock", "uv.lock", "Gemfile.lock", "composer.lock"}, base) {
		return true
	}
	for _, dir := range strings.Split(path.Dir(name), "/") {
		if slices.Contains([]string{"test", "tests", "__tests__", "__snapshots__", "testdata", "spec", "dist", "node_modules", "vendor"}, dir) {
			return true
		}
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	return strings.HasPrefix(base, "test_") || strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") ||
		strings.HasSuffix(stem, ".min") || strings.HasSuffix(stem, ".pb") || strings.HasSuffix(stem, "_generated") || strings.HasSuffix(stem, ".generated")
}

// The base chosen for each repository is kept over conversations.
const diffBasesKept = 200

func diffBasesPath() string { return filepath.Join(config.Home(), "diff-bases.json") }

func readDiffBases() map[string]string {
	kept := map[string]string{}
	if data, err := os.ReadFile(diffBasesPath()); err == nil {
		_ = json.Unmarshal(data, &kept)
	}
	return kept
}

// diffBaseOf is the base last chosen for a repository, or else the dialog's
// or the panel's own first one.
func diffBaseOf(root string, side bool) string {
	if b := readDiffBases()[root]; slices.Contains(diffBases, b) {
		return b
	}
	if side {
		return diffSession
	}
	return diffUncommitted
}

func keepDiffBase(root, base string) error {
	kept := readDiffBases()
	for k := range kept { // any of them: the file must not grow for ever
		if len(kept) < diffBasesKept {
			break
		}
		if k != diffPanelKept {
			delete(kept, k)
		}
	}
	kept[root] = base
	data, err := json.Marshal(kept)
	if err == nil {
		err = disk.Replace(diffBasesPath(), data, 0o600)
	}
	return err
}
