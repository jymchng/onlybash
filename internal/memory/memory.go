// Package memory discovers durable instructions and stores learned project
// notes. Neither is used to reconstruct session or task state.
package memory

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/errs"
)

const (
	// MaxPromptBytes bounds all instructions together: about 50,000 tokens, a
	// quarter of a 200,000 token window. One file may take all of it.
	MaxPromptBytes = 200_000
	maxFileBytes   = MaxPromptBytes
	// LargeFileChars is where a file is called large, as in Claude Code.
	LargeFileChars = 40_000
)

var errNotRegular = errors.New("not a regular file")

// File is a candidate instruction or notes file, relative to a trusted root.
type File struct {
	Root  string
	Name  string
	Scope string
	Text  string // in place of a file: a text from the settings
	Above bool   // of a folder above the project
}

// ScopeManaged marks the administrator's instructions, which nothing leaves out.
const ScopeManaged = "Managed"

//go:noinline
func (f File) Path() string { return filepath.Join(f.Root, f.Name) }

func (f File) Read() (text string, truncated bool, err error) {
	if f.Text != "" {
		return f.Text, false, nil
	}
	return read(f.Root, f.Name, maxFileBytes)
}

// Project identifies the nearest repository and returns its directories from
// root to working directory. Outside Git, the working directory is the project.
func Project(dir string) (root string, dirs []string) {
	if !filepath.IsAbs(dir) {
		return "", nil
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", nil
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", nil
	}
	for p := dir; ; p = filepath.Dir(p) {
		dirs = append(dirs, p)
		if isGitProject(p) {
			for i, j := 0, len(dirs)-1; i < j; i, j = i+1, j-1 {
				dirs[i], dirs[j] = dirs[j], dirs[i]
			}
			return p, dirs
		}
		if filepath.Dir(p) == p {
			return dir, []string{dir}
		}
	}
}

// A Git worktree has a gitfile pointing at its metadata. An empty
// .git directory or a stray regular file does not establish a project boundary.
func isGitProject(dir string) bool {
	marker := filepath.Join(dir, ".git")
	info, err := os.Stat(marker)
	if err != nil {
		return false
	}
	if info.Mode().IsRegular() {
		text, truncated, err := read(dir, ".git", 4096)
		target, ok := strings.CutPrefix(strings.TrimSpace(text), "gitdir: ")
		if err != nil || truncated || !ok || target == "" {
			return false
		}
		marker = target
		if !filepath.IsAbs(marker) {
			marker = filepath.Join(dir, marker)
		}
	} else if !info.IsDir() {
		return false
	}
	head, err := os.Stat(filepath.Join(marker, "HEAD"))
	return err == nil && head.Mode().IsRegular()
}

// Files returns instruction candidates in scope order, including a default
// OnlyBash file in each scope so the operator can create it from /memory, and
// the rules that are not for some paths only (see Index for those). above are
// the folders above the project that count, outermost first.
func Files(home, userHome string, above, dirs []string) []File {
	var files []File
	seen := map[string]bool{}
	put := func(f File) {
		if !seen[f.Path()] {
			seen[f.Path()] = true
			files = append(files, f)
		}
	}
	add := func(root, name, scope string) {
		put(File{Root: root, Name: filepath.FromSlash(name), Scope: scope})
	}
	if userHome != "" {
		add(userHome, ".claude/CLAUDE.md", "User")
		for _, name := range wholeRules(userHome, userRules, ownRules(userHome, dirs)) {
			add(userHome, name, "User")
		}
		add(userHome, ".codex/AGENTS.md", "User")
	}
	if home != "" {
		for _, name := range []string{"AGENTS.md", "CLAUDE.md", "ONLYBASH.md"} {
			add(home, name, "User")
		}
	}
	for _, f := range aboveFiles(userHome, above) {
		put(f)
	}
	for _, dir := range dirs {
		for _, f := range folderFiles(dir) {
			put(f)
		}
	}
	return files
}

func read(dir, name string, limit int) (string, bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	text, _, truncated, err := readIn(root, name, limit)
	return text, truncated, err
}

// ReadRegular reads at most limit bytes of a regular file as UTF-8; no link
// leads out of root. truncated reports a longer file.
func ReadRegular(root *os.Root, name string, limit int) (text string, truncated bool, err error) {
	text, _, truncated, err = readIn(root, name, limit)
	return text, truncated, err
}

// readIn reads the start of a regular file; no link leads out of root.
func readIn(root *os.Root, name string, limit int) (string, fs.FileInfo, bool, error) {
	data, info, truncated, err := readBytes(root, name, limit)
	return strings.ToValidUTF8(data, "\uFFFD"), info, truncated, err
}

func readBytes(root *os.Root, name string, limit int) (string, fs.FileInfo, bool, error) {
	info, err := root.Stat(name)
	if err != nil {
		return "", nil, false, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, false, errs.Errorf("%s: %w", name, errNotRegular)
	}
	f, err := root.OpenFile(name, os.O_RDONLY|nonblockRead, 0)
	if err != nil {
		return "", nil, false, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return "", nil, false, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, false, errs.Errorf("%s: %w", name, errNotRegular)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", nil, false, err
	}
	truncated := len(data) > limit
	if truncated {
		data = data[:limit]
		end := len(data) - 1
		for end > 0 && !utf8.RuneStart(data[end]) {
			end--
		}
		if !utf8.FullRune(data[end:]) {
			data = data[:end]
		}
	}
	return string(data), info, truncated, nil
}
