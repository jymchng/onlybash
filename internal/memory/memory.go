// Package memory discovers durable instructions and stores learned project
// notes. Neither is used to reconstruct session or task state.
package memory

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

const (
	NoteFile      = "MEMORY.md"
	MaxNotesBytes = 8 * 1024
	// MaxPromptBytes bounds all instructions together: about 50,000 tokens, a
	// quarter of a 200,000 token window. One file may take all of it.
	MaxPromptBytes = 200_000
	maxFileBytes   = MaxPromptBytes
	// LargeFileChars is where a file is called large, as in Claude Code.
	LargeFileChars = 40_000
)

var ErrConflict = errors.New("memory changed; read it again before saving")

var errNotRegular = errors.New("not a regular file")

// File is a candidate instruction or notes file, relative to a trusted root.
type File struct {
	Root  string
	Name  string
	Scope string
	Text  string // in place of a file: a text from the settings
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
// the rules that are not for some paths only (see Index for those).
func Files(home, userHome string, dirs []string) []File {
	var files []File
	seen := map[string]bool{}
	add := func(root, name, scope string) {
		f := File{Root: root, Name: filepath.FromSlash(name), Scope: scope}
		if !seen[f.Path()] {
			seen[f.Path()] = true
			files = append(files, f)
		}
	}
	if userHome != "" {
		add(userHome, ".claude/CLAUDE.md", "User")
		for _, name := range wholeRules(userHome, userRules) {
			add(userHome, name, "User")
		}
		add(userHome, ".codex/AGENTS.md", "User")
	}
	if home != "" {
		for _, name := range []string{"AGENTS.md", "CLAUDE.md", "ONLYBASH.md"} {
			add(home, name, "User")
		}
	}
	for _, dir := range dirs {
		for _, name := range []string{"AGENTS.md", "CLAUDE.md", ".claude/CLAUDE.md", "ONLYBASH.md", ".onlybash/ONLYBASH.md", "CLAUDE.local.md", "ONLYBASH.local.md"} {
			add(dir, name, "Project")
			if name == ".claude/CLAUDE.md" {
				for _, folder := range ruleFolders {
					for _, rule := range wholeRules(dir, folder) {
						add(dir, rule, "Project")
					}
				}
			}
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
	return strings.ToValidUTF8(string(data), "\uFFFD"), info, truncated, nil
}

// Notes is one project's editable, size-limited memory document.
type Notes struct {
	Dir string
	// Agent is the subagent whose notes they are; "" for the project's.
	Agent string
}

func (n Notes) File() File { return File{Root: n.Dir, Name: NoteFile, Scope: "Auto memory"} }

func Version(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

func (n Notes) Read() (text string, truncated bool, err error) {
	text, truncated, err = read(n.Dir, NoteFile, MaxNotesBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return text, truncated, err
}

// Save replaces the document if it still has the supplied version. An exact
// replay succeeds without a write. The lock coordinates independent runs and
// processes using this notes directory.
func (n Notes) Save(ctx context.Context, version, text string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if len(text) > MaxNotesBytes || !utf8.ValidString(text) {
		return false, errs.Errorf("memory must be UTF-8 and at most %d bytes", MaxNotesBytes)
	}
	if err := os.MkdirAll(n.Dir, 0o700); err != nil {
		return false, err
	}
	unlock, err := lockNotes(ctx, filepath.Join(n.Dir, ".lock"))
	if err != nil {
		return false, err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	current, truncated, err := n.Read()
	if err != nil {
		return false, err
	}
	if truncated {
		return false, errs.Errorf("edit %s to bring it under %d bytes before saving", NoteFile, MaxNotesBytes)
	}
	if current == text {
		return false, nil
	}
	if Version(current) != version {
		return false, ErrConflict
	}
	temp, err := os.CreateTemp(n.Dir, ".memory-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(text)
	closeErr := temp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := disk.Rename(temp.Name(), n.File().Path()); err != nil {
		return false, err
	}
	return true, nil
}
