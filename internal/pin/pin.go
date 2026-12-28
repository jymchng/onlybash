// Package pin ties an approval to content: it finds the files a command line
// names and hashes them, so that what a person approved cannot change
// unnoticed. Hooks (PRD-058) and project MCP servers use it.
package pin

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Places are the folders the words of a command are Resolved against.
type Places struct {
	Project string   // $CLAUDE_PROJECT_DIR ("" for the user's own hooks)
	Cwd     string   // relative words ("" when the folder is not known)
	Home    string   // ~ and $HOME
	Roots   []string // only files inside one of these are pinned
}

// Words are the words of a shell command that could name a file. It
// over-collects on purpose: the command is split once as a shell would
// (quotes join) and once at every quote and separator, so neither
// "$CLAUDE_PROJECT_DIR"/x.sh nor bash -c './x.sh' hides its script.
func Words(cmd string) []string {
	var out []string
	add := func(w string) {
		if w == "" {
			return
		}
		out = append(out, w)
		if _, v, ok := strings.Cut(w, "="); ok && v != "" {
			out = append(out, v) // FOO=./x, --config=./x
		}
	}
	const separators = " \t\r\n;|&()<>`"
	var word strings.Builder
	var quote rune
	esc := false
	for _, r := range cmd {
		switch {
		case esc:
			word.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case strings.ContainsRune(separators, r):
			add(word.String())
			word.Reset()
		default:
			word.WriteRune(r)
		}
	}
	add(word.String())
	for _, w := range strings.FieldsFunc(cmd, func(r rune) bool { return strings.ContainsRune(separators+`'"`, r) }) {
		add(w)
	}
	return out
}

// ProjectVars are the ways a command names the project folder.
var ProjectVars = []string{"${CLAUDE_PROJECT_DIR}", "$CLAUDE_PROJECT_DIR", "${ONLYBASH_PROJECT_DIR}", "$ONLYBASH_PROJECT_DIR"}

// File is the regular file a word names inside the pinned folders, or "".
func (p Places) File(word string) string {
	path := p.resolve(word)
	if path == "" {
		return ""
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() || !p.inside(path) {
		return ""
	}
	return path
}

// resolve is the path a word names, or "".
func (p Places) resolve(word string) string {
	expand := func(dir string, vars ...string) bool {
		for _, v := range vars {
			if rest, ok := strings.CutPrefix(word, v); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
				if dir == "" {
					return false
				}
				word = dir + rest
				break
			}
		}
		return true
	}
	if !expand(p.Project, ProjectVars...) || !expand(p.Home, "${HOME}", "$HOME", "~") || !expand(p.Cwd, "${PWD}", "$PWD") {
		return ""
	}
	if !filepath.IsAbs(word) {
		if p.Cwd == "" {
			return ""
		}
		word = filepath.Join(p.Cwd, word)
	}
	return filepath.Clean(word)
}

func within(root, path string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// inside reports whether path, as written or with its links followed, is in
// one of the pinned folders.
func (p Places) inside(path string) bool {
	real, err := filepath.EvalSymlinks(path)
	for _, r := range p.Roots {
		if within(r, path) || err == nil && within(Resolved(r), real) {
			return true
		}
	}
	return false
}

// Resolved is dir with its links followed, or dir itself when that fails.
//
//go:noinline
func Resolved(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

// HashFile is the hash of a file's content.
func HashFile(path string) (string, error) {
	f, err := disk.OpenRegular(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// MainCheckout maps a folder of a linked Git worktree to the same folder of
// its main checkout, so worktrees share an approval; any other folder is
// returned as it is. dir has its links Resolved. The link must be recorded
// on both sides: a .git file alone can come with an unpacked archive, and
// would let a stranger's folder borrow another project's approval.
func MainCheckout(dir string) string {
	if OfPullRequest(dir) {
		return dir
	}
	for top := dir; ; top = filepath.Dir(top) {
		dotGit := filepath.Join(top, ".git")
		st, err := os.Lstat(dotGit)
		if err != nil {
			if filepath.Dir(top) == top {
				return dir
			}
			continue
		}
		if !st.Mode().IsRegular() {
			return dir
		}
		admin, ok := strings.CutPrefix(readLine(dotGit), "gitdir:")
		if !ok {
			return dir
		}
		if admin = strings.TrimSpace(admin); !filepath.IsAbs(admin) {
			admin = filepath.Join(top, admin)
		}
		admin = Resolved(admin)
		common := filepath.Dir(filepath.Dir(admin))
		if filepath.Base(filepath.Dir(admin)) != "worktrees" || filepath.Base(common) != ".git" {
			return dir
		}
		back := readLine(filepath.Join(admin, "gitdir"))
		if back != "" && !filepath.IsAbs(back) {
			back = filepath.Join(admin, back)
		}
		if back == "" || Resolved(back) != dotGit {
			return dir
		}
		rel, err := filepath.Rel(top, dir)
		if err != nil {
			return dir
		}
		return filepath.Join(filepath.Dir(common), rel)
	}
}

var pullRequestTree = lazyregexp.New(`(?i)[/\\]\.onlybash[/\\]worktrees[/\\]pr-[0-9]+([/\\]|$)`)

// OfPullRequest reports whether dir is in the worktree of a pull request
// (--worktree "#123"). Somebody else may have written what is in it, so it
// shares no trust and no approval with the main checkout.
func OfPullRequest(dir string) bool { return pullRequestTree.MatchString(dir) }

func readLine(path string) string {
	data, err := disk.ReadRegular(path, 1<<16)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
