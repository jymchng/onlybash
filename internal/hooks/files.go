package hooks

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// places are the folders the words of a command are resolved against.
type places struct {
	project string   // $CLAUDE_PROJECT_DIR ("" for the user's own hooks)
	cwd     string   // relative words ("" when the folder is not known)
	home    string   // ~ and $HOME
	roots   []string // only files inside one of these are pinned
}

// commandWords are the words of a shell command that could name a file. It
// over-collects on purpose: the command is split once as a shell would
// (quotes join) and once at every quote and separator, so neither
// "$CLAUDE_PROJECT_DIR"/x.sh nor bash -c './x.sh' hides its script.
func commandWords(cmd string) []string {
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

func (h Handler) words() []string {
	words := commandWords(h.Command)
	if h.hasArgs {
		words = append(words, h.Command)
	}
	for _, a := range h.Args {
		words = append(append(words, a), commandWords(a)...)
	}
	slices.Sort(words)
	return slices.Compact(words)
}

var projectVars = []string{"${CLAUDE_PROJECT_DIR}", "$CLAUDE_PROJECT_DIR", "${ONLYBASH_PROJECT_DIR}", "$ONLYBASH_PROJECT_DIR"}

// resolve is the file a word names, or "".
func (p places) resolve(word string) string {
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
	if !expand(p.project, projectVars...) || !expand(p.home, "${HOME}", "$HOME", "~") || !expand(p.cwd, "${PWD}", "$PWD") {
		return ""
	}
	if !filepath.IsAbs(word) {
		if p.cwd == "" {
			return ""
		}
		word = filepath.Join(p.cwd, word)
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
func (p places) inside(path string) bool {
	real, err := filepath.EvalSymlinks(path)
	for _, r := range p.roots {
		if within(r, path) || err == nil && within(resolved(r), real) {
			return true
		}
	}
	return false
}

func resolved(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

// pin hashes every regular file the handler's words name, by word.
func (h Handler) pin(p places) (map[string]string, error) {
	out := map[string]string{}
	for _, w := range h.words() {
		path := p.resolve(w)
		if path == "" {
			continue
		}
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || !p.inside(path) {
			continue
		}
		sum, err := hashFile(path)
		if err != nil {
			return nil, fmt.Errorf("hash %s: %w", w, err)
		}
		out[w] = sum
	}
	return out, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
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

// openEnded are the words of a user's own hook that name whatever the open
// project has there, which no approval can pin.
func (h Handler) openEnded() []string {
	var out []string
	for _, w := range h.words() {
		rel := strings.HasPrefix(w, "./") || strings.HasPrefix(w, "../")
		for _, v := range append([]string{"$PWD", "${PWD}"}, projectVars...) {
			rel = rel || strings.HasPrefix(w, v+"/")
		}
		if rel {
			out = append(out, w)
		}
	}
	return out
}

// mainCheckout maps a folder of a linked Git worktree to the same folder of
// its main checkout, so worktrees share an approval; any other folder is
// returned as it is. dir has its links resolved. The link must be recorded
// on both sides: a .git file alone can come with an unpacked archive, and
// would let a stranger's folder borrow another project's approval.
func mainCheckout(dir string) string {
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
		admin = resolved(admin)
		common := filepath.Dir(filepath.Dir(admin))
		if filepath.Base(filepath.Dir(admin)) != "worktrees" || filepath.Base(common) != ".git" {
			return dir
		}
		back := readLine(filepath.Join(admin, "gitdir"))
		if back != "" && !filepath.IsAbs(back) {
			back = filepath.Join(admin, back)
		}
		if back == "" || resolved(back) != dotGit {
			return dir
		}
		rel, err := filepath.Rel(top, dir)
		if err != nil {
			return dir
		}
		return filepath.Join(filepath.Dir(common), rel)
	}
}

func readLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 1<<16 {
		return ""
	}
	return strings.TrimSpace(string(data))
}
